package remotelog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sipcapture/heplify-server/decoder"
)

func TestRTCPWithCID(t *testing.T) {
	out, err := rtcpWithCID(`{"ssrc":1,"type":200}`, "call-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	if got["cid"] != "call-1" || got["type"] != float64(200) {
		t.Fatalf("unexpected document: %s", out)
	}

	// Valid JSON that is not an object must be rejected, not panic.
	for _, payload := range []string{"null", " null ", "1", `"x"`, "[1,2]", "true", "", "{", "{}x"} {
		if out, err := rtcpWithCID(payload, "call-1"); err == nil {
			t.Errorf("payload %q: expected error, got %s", payload, out)
		}
	}
}

func rtcpTestPackets() []*decoder.HEP {
	now := time.Now()
	var pkts []*decoder.HEP
	for _, payload := range []string{"null", "[]", "7", `{"ssrc":1,"type":200}`} {
		pkts = append(pkts, &decoder.HEP{
			ProtoString: "rtcp",
			ProtoType:   5,
			Payload:     payload,
			CID:         "call-1",
			Timestamp:   now,
		})
	}
	return pkts
}

func runOutput(t *testing.T, start func(chan *decoder.HEP)) {
	t.Helper()
	hCh := make(chan *decoder.HEP, 8)
	for _, pkt := range rtcpTestPackets() {
		hCh <- pkt
	}
	close(hCh)
	done := make(chan struct{})
	go func() {
		defer close(done)
		start(hCh)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("output loop did not return")
	}
}

func newSink(t *testing.T) (*httptest.Server, chan string) {
	t.Helper()
	bodies := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, bodies
}

func TestLokiStartSurvivesNonObjectRTCP(t *testing.T) {
	withConfig(t, func() {
		srv, bodies := newSink(t)
		l := &Loki{URL: srv.URL + postPathOne, BatchWait: time.Hour, BatchSize: 1 << 20, AllowOutOfOrder: true}
		runOutput(t, l.start)
		select {
		case <-bodies:
		default:
			t.Fatal("loki batch was not flushed")
		}
	})
}

func TestLineprotoStartSurvivesNonObjectRTCP(t *testing.T) {
	withConfig(t, func() {
		srv, bodies := newSink(t)
		l := &Lineproto{URL: srv.URL + lineprotoPostPath, BatchWait: time.Hour, BatchSize: 1 << 20}
		runOutput(t, l.start)
		select {
		case body := <-bodies:
			if !strings.Contains(body, "call-1") {
				t.Fatalf("flushed batch lacks the rtcp entries: %q", body)
			}
		default:
			t.Fatal("lineproto batch was not flushed")
		}
	})
}
