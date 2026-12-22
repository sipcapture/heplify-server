package metric

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/VictoriaMetrics/fastcache"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sipcapture/heplify-server/decoder"
	"github.com/sipcapture/heplify-server/sipparser"
)

const (
	lvTargetIP   = "10.99.0.1"
	lvTargetName = "lv_target"
)

// newLVPrometheus builds a Prometheus handler without setup(), so the tests
// do not depend on config.Setting.
func newLVPrometheus(t *testing.T, targetEmpty bool) *Prometheus {
	t.Helper()
	p := &Prometheus{
		TargetConf: new(sync.RWMutex),
		cache:      fastcache.New(1024 * 1024),
	}
	if targetEmpty {
		p.TargetEmpty = true
		return p
	}
	if err := p.setTargets([]string{lvTargetIP}, []string{lvTargetName}); err != nil {
		t.Fatal(err)
	}
	return p
}

// lvSIPPacket builds a minimal SIP packet. Call-IDs must be unique across
// tests, otherwise the dedup cache in the TargetEmpty branch skips the packet.
func lvSIPPacket(callID, srcIP string) *decoder.HEP {
	return &decoder.HEP{
		ProtoType:   1,
		ProtoString: "sip",
		SrcIP:       srcIP,
		DstIP:       "10.99.0.9",
		NodeName:    "lvnode",
		SID:         callID,
		Timestamp:   time.Now(),
		SIP: &sipparser.SipMsg{
			FirstMethod: "INVITE",
			CseqMethod:  "INVITE",
		},
	}
}

func methodCount(t *testing.T, lvs ...string) float64 {
	t.Helper()
	m, err := methodResponses.GetMetricWithLabelValues(lvs...)
	if err != nil {
		t.Fatal(err)
	}
	return testutil.ToFloat64(m)
}

func TestLabelValue(t *testing.T) {
	if got := labelValue("INVITE"); got != "INVITE" {
		t.Fatalf("valid value changed: %q", got)
	}
	if got := labelValue("IN\xffVITE"); got != "IN\uFFFDVITE" {
		t.Fatalf("invalid value not replaced: %q", got)
	}
}

func TestExposePacketBadFirstMethod(t *testing.T) {
	for _, targetEmpty := range []bool{true, false} {
		p := newLVPrometheus(t, targetEmpty)
		pkt := lvSIPPacket(fmt.Sprintf("lv-bad-first-%v", targetEmpty), lvTargetIP)
		pkt.SIP.FirstMethod = "IN\xffVITE"

		labels := []string{lvTargetName, "src", "lvnode", "IN\uFFFDVITE", "INVITE"}
		if targetEmpty {
			labels = []string{"", "", "lvnode", "IN\uFFFDVITE", "INVITE"}
		}
		before := methodCount(t, labels...)
		p.exposePacket(pkt)
		if got := methodCount(t, labels...); got != before+1 {
			t.Fatalf("targetEmpty=%v: counter %v, want %v", targetEmpty, got, before+1)
		}
		if pkt.SIP.FirstMethod != "IN\xffVITE" {
			t.Fatalf("packet was modified: %q", pkt.SIP.FirstMethod)
		}
	}
}

func TestExposePacketBadCseqMethod(t *testing.T) {
	for _, targetEmpty := range []bool{true, false} {
		p := newLVPrometheus(t, targetEmpty)
		pkt := lvSIPPacket(fmt.Sprintf("lv-bad-cseq-%v", targetEmpty), lvTargetIP)
		pkt.SIP.CseqMethod = "INV\xffITE"

		labels := []string{lvTargetName, "src", "lvnode", "INVITE", "INV\uFFFDITE"}
		if targetEmpty {
			labels = []string{"", "", "lvnode", "INVITE", "INV\uFFFDITE"}
		}
		before := methodCount(t, labels...)
		p.exposePacket(pkt)
		if got := methodCount(t, labels...); got != before+1 {
			t.Fatalf("targetEmpty=%v: counter %v, want %v", targetEmpty, got, before+1)
		}
		if pkt.SIP.CseqMethod != "INV\xffITE" {
			t.Fatalf("packet was modified: %q", pkt.SIP.CseqMethod)
		}
	}
}

func TestExposePacketBadNodeName(t *testing.T) {
	for _, targetEmpty := range []bool{true, false} {
		p := newLVPrometheus(t, targetEmpty)
		pkt := lvSIPPacket(fmt.Sprintf("lv-bad-node-%v", targetEmpty), lvTargetIP)
		pkt.NodeName = "lv\xffnode"

		labels := []string{lvTargetName, "src", "lv\uFFFDnode", "INVITE", "INVITE"}
		if targetEmpty {
			labels = []string{"", "", "lv\uFFFDnode", "INVITE", "INVITE"}
		}
		before := methodCount(t, labels...)
		p.exposePacket(pkt)
		if got := methodCount(t, labels...); got != before+1 {
			t.Fatalf("targetEmpty=%v: counter %v, want %v", targetEmpty, got, before+1)
		}
		if pkt.NodeName != "lv\xffnode" {
			t.Fatalf("packet was modified: %q", pkt.NodeName)
		}
	}
}

func TestExposePacketBadReasonCause(t *testing.T) {
	for _, targetEmpty := range []bool{true, false} {
		p := newLVPrometheus(t, targetEmpty)
		pkt := lvSIPPacket(fmt.Sprintf("lv-bad-reason-%v", targetEmpty), lvTargetIP)
		pkt.SIP.FirstMethod = "BYE"
		pkt.SIP.CseqMethod = "BYE"
		pkt.SIP.ReasonVal = "Q.850;cause=1\xff6"

		target := lvTargetName
		if targetEmpty {
			target = ""
		}
		m, err := reasonCause.GetMetricWithLabelValues(target, "1\uFFFD6", "BYE")
		if err != nil {
			t.Fatal(err)
		}
		before := testutil.ToFloat64(m)
		p.exposePacket(pkt)
		if got := testutil.ToFloat64(m); got != before+1 {
			t.Fatalf("targetEmpty=%v: counter %v, want %v", targetEmpty, got, before+1)
		}
		if pkt.SIP.ReasonVal != "Q.850;cause=1\xff6" {
			t.Fatalf("packet was modified: %q", pkt.SIP.ReasonVal)
		}
	}
}

func TestExposePacketBadHoraclifixName(t *testing.T) {
	p := newLVPrometheus(t, true)
	pkt := &decoder.HEP{
		ProtoType:   38,
		ProtoString: "horaclifix",
		NodeName:    "lvnode",
		SID:         "lv-horaclifix",
		Timestamp:   time.Now(),
		Payload:     "{\"NAME\":\"sbc\xff1\",\"INC_REALM\":\"inc\xffrealm\",\"OUT_REALM\":\"out\xffrealm\",\"INC_MOS\":400}",
	}

	p.exposePacket(pkt)

	m, err := horaclifixRtpMOS.GetMetricWithLabelValues("sbc\uFFFD1", "inc", "inc\uFFFDrealm", "out\uFFFDrealm")
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(m); got != 4 {
		t.Fatalf("gauge %v, want 4", got)
	}
}

func TestExposePacketCleanInvite(t *testing.T) {
	for _, targetEmpty := range []bool{true, false} {
		p := newLVPrometheus(t, targetEmpty)
		pkt := lvSIPPacket(fmt.Sprintf("lv-clean-%v", targetEmpty), lvTargetIP)

		labels := []string{lvTargetName, "src", "lvnode", "INVITE", "INVITE"}
		if targetEmpty {
			labels = []string{"", "", "lvnode", "INVITE", "INVITE"}
		}
		before := methodCount(t, labels...)
		p.exposePacket(pkt)
		if got := methodCount(t, labels...); got != before+1 {
			t.Fatalf("targetEmpty=%v: counter %v, want %v", targetEmpty, got, before+1)
		}
	}
}

// TestExposeSafeRecovers feeds a packet to an uninitialized handler: the nil
// TargetConf panics inside exposePacket and exposeSafe must recover it.
func TestExposeSafeRecovers(t *testing.T) {
	p := &Prometheus{}
	p.exposeSafe(lvSIPPacket("lv-recover", lvTargetIP))
}
