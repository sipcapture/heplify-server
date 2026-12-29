package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sipcapture/heplify-server/decoder"
	"github.com/valyala/bytebufferpool"
)

func TestPGText(t *testing.T) {
	cases := map[string]string{
		"alice":        "alice",
		"ali\xffce":    "ali\uFFFDce",
		"ali\x00ce":    "alice",
		"\xfe\x00\xff": "\uFFFD\uFFFD",
		"grüße":        "grüße",
	}
	for in, want := range cases {
		if got := pgText(in); got != want {
			t.Errorf("pgText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPGJSON(t *testing.T) {
	cases := map[string]string{
		`{"a":"b"}`:          `{"a":"b"}`,
		`{"a":"x\u0000y"}`:   `{"a":"x\ufffdy"}`,
		`{"a":"x\\u0000y"}`:  `{"a":"x\\u0000y"}`,
		`{"a":"x\\\u0000y"}`: `{"a":"x\\\ufffdy"}`,
		"{\"a\":\"\xff\"}":   "{\"a\":\"\uFFFD\"}",
		`{"a":"\u00001"}`:    `{"a":"\ufffd1"}`,
	}
	for in, want := range cases {
		if got := pgJSON(in); got != want {
			t.Errorf("pgJSON(%q) = %q, want %q", in, got, want)
		}
	}
}

// A HEP sender sets the node name and password; they must not break the JSON
// of protocol_header and data_header (GHSA-7v52-3ffc-h3g2).
func TestProtoHeaderEscapesNodeName(t *testing.T) {
	h := &decoder.HEP{
		Version: 2, Protocol: 17, SrcIP: "192.0.2.10", DstIP: "192.0.2.20",
		Timestamp: time.Unix(1, 0), ProtoType: 1,
		NodeName: "node\"1\\\x00\xff", NodePW: `pw"x`, CID: "c\"id",
		ProtoString: `pro"to`,
	}
	bb := bytebufferpool.Get()
	defer bytebufferpool.Put(bb)

	for name, s := range map[string]string{
		"protocol_header": pgJSON(makeProtoHeader(h, bb)),
		"rtc data_header": pgJSON(makeRTCDataHeader(h, bb)),
	} {
		if !utf8.ValidString(s) {
			t.Errorf("%s is not valid UTF-8: %q", name, s)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Errorf("%s is not valid JSON: %v: %s", name, err, s)
		}
	}
}

func TestISUPHeaderEscapesStrings(t *testing.T) {
	bb := bytebufferpool.Get()
	defer bytebufferpool.Put(bb)
	_, s := makeISUPDataHeader([]byte(`{"cic":1,"dpc":2,"opc":3,"msg_name":"I\"AM","called_number":{"num":"1\\2"},"calling_number":{"num":"3"}}`), bb)
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not valid JSON: %v: %s", err, s)
	}
	if m["msg_name"] != `I"AM` || m["called_number"] != `1\2` {
		t.Fatalf("unexpected values: %v", m)
	}
}

// TestPostgresBulkInsertBadRow needs a PostgreSQL server, for example
// HEPLIFY_TEST_PG_DSN="postgres://postgres:pw@127.0.0.1:5432/postgres?sslmode=disable".
func TestPostgresBulkInsertBadRow(t *testing.T) {
	dsn := os.Getenv("HEPLIFY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("HEPLIFY_TEST_PG_DSN not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	table := fmt.Sprintf("hep_test_%d", time.Now().UnixNano())
	if _, err := db.Exec(`CREATE TABLE ` + table + ` (sid varchar NOT NULL, create_date timestamptz NOT NULL,
		protocol_header jsonb NOT NULL, data_header jsonb NOT NULL, raw bytea NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE ` + table)
	query := "COPY " + table + "(sid,create_date,protocol_header,data_header,raw) FROM STDIN"

	date := time.Now().Format(time.RFC3339Nano)
	var rows []any
	for i := 0; i < 10; i++ {
		rows = append(rows, fmt.Sprintf("ok-%d", i), date, `{"a":1}`, `{"b":"x"}`, []byte("raw\xff"))
		if i == 3 {
			// Fixed by sanitizing: invalid UTF-8, NUL and \u0000.
			rows = append(rows, "bad\xff\x00sid", date, "{\"captureId\":\"n\\u0000\xff\"}", "{\"from_user\":\"ali\xffce\"}", []byte("raw\xff\x00"))
		}
		if i == 6 {
			// Not fixable: not JSON at all. Only this row may be lost.
			rows = append(rows, "notjson", date, `{"a":1}`, `{not json`, []byte("raw"))
		}
	}
	p := &Postgres{db: db}
	p.bulkInsert(query, rows)

	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 11 {
		t.Fatalf("stored %d rows, want 11 (10 good + 1 sanitized)", n)
	}
	var raw []byte
	if err := db.QueryRow(`SELECT raw FROM `+table+` WHERE sid = $1`, "bad\uFFFDsid").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if string(raw) != "raw\xff\x00" {
		t.Fatalf("raw changed: %q", raw)
	}
}
