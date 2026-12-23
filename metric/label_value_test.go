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

// TestExposePacketBadTargetName covers the script-set pkt.TargetName, which
// reaches methodResponses only in the TargetEmpty branch.
func TestExposePacketBadTargetName(t *testing.T) {
	p := newLVPrometheus(t, true)
	pkt := lvSIPPacket("lv-bad-target-name", lvTargetIP)
	pkt.TargetName = "sbc\xffname"

	labels := []string{"sbc\uFFFDname", "", "lvnode", "INVITE", "INVITE"}
	before := methodCount(t, labels...)
	p.exposePacket(pkt)
	if got := methodCount(t, labels...); got != before+1 {
		t.Fatalf("counter %v, want %v", got, before+1)
	}
	if pkt.TargetName != "sbc\xffname" {
		t.Fatalf("packet was modified: %q", pkt.TargetName)
	}
}

// TestSetTargetsBadName covers the sanitizing of configured target names in
// setTargets: methodResponses and srd must use the sanitized name.
func TestSetTargetsBadName(t *testing.T) {
	p := &Prometheus{
		TargetConf: new(sync.RWMutex),
		cache:      fastcache.New(1024 * 1024),
	}
	if err := p.setTargets([]string{lvTargetIP}, []string{"lv\xfftarget"}); err != nil {
		t.Fatal(err)
	}

	inv := lvSIPPacket("lv-bad-settargets", lvTargetIP)
	labels := []string{"lv\uFFFDtarget", "src", "lvnode", "INVITE", "INVITE"}
	before := methodCount(t, labels...)
	p.exposePacket(inv)
	if got := methodCount(t, labels...); got != before+1 {
		t.Fatalf("counter %v, want %v", got, before+1)
	}

	// A 200 answer back to the target IP completes the SRD measurement.
	resp := lvSIPPacket("lv-bad-settargets", "10.99.0.9")
	resp.DstIP = lvTargetIP
	resp.SIP.FirstMethod = "200"
	resp.Timestamp = inv.Timestamp.Add(50 * time.Millisecond)
	p.exposePacket(resp)

	g, err := srd.GetMetricWithLabelValues("lv\uFFFDtarget", "lvnode")
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(g); got != float64(50*time.Millisecond) {
		t.Fatalf("srd %v, want %v", got, float64(50*time.Millisecond))
	}
}

// TestSetTargetsBadNameCIDR covers the cidrTarget.name path in setTargets.
func TestSetTargetsBadNameCIDR(t *testing.T) {
	p := &Prometheus{
		TargetConf: new(sync.RWMutex),
		cache:      fastcache.New(1024 * 1024),
	}
	if err := p.setTargets([]string{"10.99.0.0/24"}, []string{"cidr\xfftarget"}); err != nil {
		t.Fatal(err)
	}

	pkt := lvSIPPacket("lv-bad-cidr", "10.99.0.5")
	labels := []string{"cidr\uFFFDtarget", "src", "lvnode", "INVITE", "INVITE"}
	before := methodCount(t, labels...)
	p.exposePacket(pkt)
	if got := methodCount(t, labels...); got != before+1 {
		t.Fatalf("counter %v, want %v", got, before+1)
	}
}

// TestExposeRecoversAndContinues feeds the expose loop a packet that panics
// (nil TargetConf) followed by a second packet, and checks the second one is
// still counted: one panic must not stop the loop.
func TestExposeRecoversAndContinues(t *testing.T) {
	p := &Prometheus{cache: fastcache.New(1024 * 1024)}
	ch := make(chan *decoder.HEP, 2)
	ch <- lvSIPPacket("lv-expose-panic", lvTargetIP)
	ch <- &decoder.HEP{
		ProtoType:   999,
		ProtoString: "999",
		NodeName:    "lvexposenode",
		Timestamp:   time.Now(),
	}
	close(ch)

	m, err := packetsByType.GetMetricWithLabelValues("lvexposenode", "999")
	if err != nil {
		t.Fatal(err)
	}
	before := testutil.ToFloat64(m)
	p.expose(ch)
	if got := testutil.ToFloat64(m); got != before+1 {
		t.Fatalf("second packet not counted after panic: %v, want %v", got, before+1)
	}
}
