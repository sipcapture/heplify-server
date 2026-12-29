package database

import (
	"strings"
	"unicode/utf8"
)

// pgRowCols is the number of values per row in the COPY statements of postgres.go.
const pgRowCols = 5

// pgText makes s acceptable to a PostgreSQL text column: invalid UTF-8 is
// replaced with U+FFFD and NUL bytes are removed. PostgreSQL rejects both, and
// one such value makes the whole COPY batch fail (GHSA-7v52-3ffc-h3g2).
func pgText(s string) string {
	if utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 {
		return s
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.ReplaceAll(s, "\x00", "")
}

// pgJSON makes JSON text acceptable to a PostgreSQL jsonb column. Besides what
// pgText does, it replaces the escape \u0000, which jsonb cannot store, with
// \ufffd. Escaped backslashes are skipped, so a literal `\\u0000` stays as it is.
func pgJSON(s string) string {
	s = pgText(s)
	if !strings.Contains(s, `\u0000`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		if strings.HasPrefix(s[i+1:], "u0000") {
			b.WriteString(`\ufffd`)
			i += 5
			continue
		}
		b.WriteByte(c)
		b.WriteByte(s[i+1])
		i++
	}
	return b.String()
}

// sanitizePGRows fixes, in place, the text columns of rows laid out as
// sid, create_date, protocol_header, data_header, raw. raw is bytea and keeps
// its original bytes (#540).
func sanitizePGRows(rows []any) {
	for i := 0; i+pgRowCols <= len(rows); i += pgRowCols {
		if s, ok := rows[i].(string); ok {
			rows[i] = pgText(s)
		}
		if s, ok := rows[i+2].(string); ok {
			rows[i+2] = pgJSON(s)
		}
		if s, ok := rows[i+3].(string); ok {
			rows[i+3] = pgJSON(s)
		}
	}
}
