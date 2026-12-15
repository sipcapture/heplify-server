package decoder

import (
	"testing"

	"github.com/sipcapture/heplify-server/config"
)

// A HEPv1/v2 packet shorter than its header must be rejected with an error,
// never panic: the ingest worker has no per-packet recover before it returns,
// so a panic here kills the worker (see parseHEP2 bounds). One short packet
// per worker otherwise disables all HEP ingest. Issue #520.
func TestParseHEPv2ShortDoesNotPanic(t *testing.T) {
	config.Setting.HEPv2Enable = true
	defer func() { config.Setting.HEPv2Enable = false }()

	cases := [][]byte{
		{0x02},                   // version byte only
		{0x02, 0x00, 0x0a, 0x11}, // IPv6 family, truncated before addresses
		{0x02, 0x00, 0x02, 0x11, 0, 0, 0, 0, 10, 0, 0, 1, 10, 0, 0, 2}, // v2 IPv4, no timestamp block
		{0x01, 0x00, 0x02, 0x11, 0, 0},                                 // HEPv1, truncated ports
	}
	for _, pkt := range cases {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parse(% x) panicked: %v", pkt, r)
				}
			}()
			if _, err := DecodeHEP(pkt); err == nil {
				t.Errorf("parse(% x) returned no error for a short packet", pkt)
			}
		}()
	}
}

// "HEP3" magic with fewer than 6 bytes must not panic reading the length field.
func TestParseHEP3ShortDoesNotPanic(t *testing.T) {
	for _, pkt := range [][]byte{[]byte("HEP3"), []byte("HEP3\x00")} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parse(% x) panicked: %v", pkt, r)
				}
			}()
			if _, err := DecodeHEP(pkt); err == nil {
				t.Errorf("parse(% x) returned no error", pkt)
			}
		}()
	}
}
