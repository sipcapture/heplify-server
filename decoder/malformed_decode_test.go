package decoder

import "testing"

// A protobuf-encapsulated HEP packet with field 11 (NodePW) carrying a length
// varint near max uint64. iNdEx+intStringLen overflows to a negative postIndex,
// the "postIndex > l" guard passes, and the slice expression panics.
var overflowPkt = []byte("Z\xff\xff\xff\xff\xff\xff\xff\xff\x7f")

// DecodeHEP must turn a malformed packet into an error, never panic: the ingest
// workers call it with no per-packet recover, so a panic kills the goroutine.
func TestDecodeHEPDoesNotPanic(t *testing.T) {
	_, err := DecodeHEP(overflowPkt)
	if err == nil {
		t.Fatal("expected a decode error for the malformed packet")
	}
}

// Mirrors server.worker: a single recover for the whole goroutine, outside the
// loop. One crafted packet ends the goroutine; after NumCPU such packets every
// worker is gone and the server silently stops decoding.
func TestOneBadPacketKillsAWorker(t *testing.T) {
	in := make(chan []byte, 4)
	in <- overflowPkt            // crafted
	in <- []byte("HEP3\x00\x06") // a normal packet the worker should have reached
	close(in)

	processed := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { recover() }() // the worker's single top-level recover
		for msg := range in {
			_, _ = DecodeHEP(msg)
			processed++
		}
	}()
	<-done
	if processed != 2 {
		t.Fatalf("worker died mid-queue: processed %d of 2 packets", processed)
	}
}
