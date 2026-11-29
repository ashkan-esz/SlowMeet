package media

import (
	"bytes"
	"testing"

	"github.com/pion/rtp"
)

// egressReuseFixture is a resolved receiver whose mid is "4", with one
// publisher packet that carries an extension (ID 9) the receiver must not see.
func egressReuseFixture(seq uint16, payload []byte) (*egressHeaderExtensions, *rtp.Packet) {
	e := &egressHeaderExtensions{resolved: true, midID: 4, mid: []byte("4")}
	p := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: 9000, SSRC: 1, PayloadType: 96}, Payload: payload}
	_ = p.Header.SetExtension(9, []byte{0xAA, 0xBB})
	return e, p
}

// The egress packet is reused by the receiver's next write. Callers must not
// retain it past WriteRTP: the bytes of an earlier write stay as they were
// sent, and only the latest result carries the next packet's values.
func TestEgressPacketReuseDoesNotAlterPreviousWrite(t *testing.T) {
	t.Parallel()
	e, p1 := egressReuseFixture(100, []byte{1, 2, 3})
	_, p2 := egressReuseFixture(101, []byte{4, 5, 6, 7})

	out1 := e.packet(p1)
	raw1, err := out1.Marshal()
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	saved := bytes.Clone(raw1)

	out2 := e.packet(p2)
	if out1 != out2 {
		t.Fatal("the resolved egress packet is expected to be reused across writes (callers must not retain it)")
	}
	if !bytes.Equal(raw1, saved) {
		t.Fatal("the first write's bytes changed when the next packet was prepared")
	}

	var sent1, sent2 rtp.Packet
	if err := sent1.Unmarshal(saved); err != nil {
		t.Fatalf("unmarshal first: %v", err)
	}
	raw2, err := out2.Marshal()
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if err := sent2.Unmarshal(raw2); err != nil {
		t.Fatalf("unmarshal second: %v", err)
	}
	if sent1.SequenceNumber != 100 || !bytes.Equal(sent1.Payload, []byte{1, 2, 3}) {
		t.Fatalf("first write = seq %d payload %v, want seq 100 payload [1 2 3]", sent1.SequenceNumber, sent1.Payload)
	}
	if sent2.SequenceNumber != 101 || !bytes.Equal(sent2.Payload, []byte{4, 5, 6, 7}) {
		t.Fatalf("second write = seq %d payload %v, want seq 101 payload [4 5 6 7]", sent2.SequenceNumber, sent2.Payload)
	}
	for name, sent := range map[string]rtp.Packet{"first": sent1, "second": sent2} {
		if sent.Header.GetExtension(9) != nil {
			t.Fatalf("%s write forwarded the publisher's extension", name)
		}
		if got := string(sent.Header.GetExtension(4)); got != "4" {
			t.Fatalf("%s write mid = %q, want \"4\"", name, got)
		}
	}

	// The publisher's packets are untouched.
	if p1.Header.SequenceNumber != 100 || p2.Header.SequenceNumber != 101 {
		t.Fatal("the publisher's packet sequence numbers were modified")
	}
	if got := p1.Header.GetExtension(9); !bytes.Equal(got, []byte{0xAA, 0xBB}) {
		t.Fatalf("the publisher's extension changed to %v", got)
	}
}

// The transport-cc interceptor appends its extension to the packet it is
// handed. That append must not write into the reused mid storage, so the
// next write still carries only its own mid. The stamp is made on a struct
// copy, as pion's WriteRTP does with its pooled packet.
func TestEgressMidSurvivesStamperAppend(t *testing.T) {
	t.Parallel()
	e, p1 := egressReuseFixture(200, []byte{1})
	_, p2 := egressReuseFixture(201, []byte{2})

	out := e.packet(p1)
	cp := *out
	if err := cp.Header.SetExtension(5, []byte{1, 2}); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if got := cp.Header.GetExtension(5); !bytes.Equal(got, []byte{1, 2}) {
		t.Fatalf("stamp not applied: %v", got)
	}

	out2 := e.packet(p2)
	if len(out2.Header.Extensions) != 1 {
		t.Fatalf("next write has %d extensions, want only the mid", len(out2.Header.Extensions))
	}
	if got := string(out2.Header.GetExtension(4)); got != "4" {
		t.Fatalf("next write mid = %q, want \"4\"", got)
	}
	if out2.Header.GetExtension(5) != nil {
		t.Fatal("the previous write's stamp leaked into the next write")
	}
}

// AllocsPerRun cannot run in a parallel test, so this one is serial.
// Once the receiver's mid is resolved, the forwarded packet is built without
// allocating. An unresolved (nil) receiver keeps the copying behaviour.
func TestEgressPacketAllocsResolved(t *testing.T) {
	e, p := egressReuseFixture(300, []byte{1, 2, 3})
	if allocs := testing.AllocsPerRun(1000, func() { _ = e.packet(p) }); allocs != 0 {
		t.Fatalf("resolved egress packet allocated %v times per write, want 0", allocs)
	}

	var nilEgress *egressHeaderExtensions
	first := nilEgress.packet(p)
	if first == p {
		t.Fatal("a nil egress with a publisher extension must return a copy")
	}
	if first.Header.Extension || len(first.Header.Extensions) != 0 {
		t.Fatalf("nil egress forwarded the publisher's extensions: %+v", first.Header.Extensions)
	}
	if second := nilEgress.packet(p); second == first {
		t.Fatal("a nil egress must not share its result between calls")
	}
	if p.Header.GetExtension(9) == nil {
		t.Fatal("the publisher's packet lost its extension")
	}
}

// The audio rebase keeps one receiver's sequence and timestamp continuous. Its
// result is reused by the next packet; what was written for the first packet
// must still be the values that were sent.
func TestAudioRebaseReuseKeepsWrittenValues(t *testing.T) {
	t.Parallel()
	predecessor := &publicationTarget{}
	predecessor.lastAudio.Store(uint64(65534)<<32 | uint64(4_000_000_000))
	predecessor.hasLastAudio.Store(true)
	rebase := &audioRebase{predecessor: predecessor}

	a := &rtp.Packet{Header: rtp.Header{SequenceNumber: 1200, Timestamp: 77}, Payload: []byte{1}}
	b := &rtp.Packet{Header: rtp.Header{SequenceNumber: 1201, Timestamp: 77 + 960}, Payload: []byte{2}}

	first := rebase.apply(a)
	seq1, ts1 := first.SequenceNumber, first.Timestamp
	raw1, err := first.Marshal()
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	if seq1 != 65535 || ts1 != 4_000_000_000+audioRebaseFrameTicks {
		t.Fatalf("first = seq %d ts %d, want seq 65535 ts %d", seq1, ts1, uint32(4_000_000_000+audioRebaseFrameTicks))
	}

	second := rebase.apply(b)
	if second.SequenceNumber != 0 || second.Timestamp != 4_000_000_000+2*audioRebaseFrameTicks {
		t.Fatalf("second = seq %d ts %d, want seq 0 ts %d", second.SequenceNumber, second.Timestamp, uint32(4_000_000_000+2*audioRebaseFrameTicks))
	}
	var sent rtp.Packet
	if err := sent.Unmarshal(raw1); err != nil {
		t.Fatalf("unmarshal first: %v", err)
	}
	if sent.SequenceNumber != seq1 || sent.Timestamp != ts1 {
		t.Fatalf("written first packet = seq %d ts %d, want seq %d ts %d", sent.SequenceNumber, sent.Timestamp, seq1, ts1)
	}
	if a.SequenceNumber != 1200 || a.Timestamp != 77 || b.SequenceNumber != 1201 || b.Timestamp != 77+960 {
		t.Fatal("the shared input packets were modified")
	}
}

func TestAudioRebaseApplyAllocsResolved(t *testing.T) {
	predecessor := &publicationTarget{}
	predecessor.lastAudio.Store(uint64(10)<<32 | uint64(20))
	predecessor.hasLastAudio.Store(true)
	rebase := &audioRebase{predecessor: predecessor}
	p := &rtp.Packet{Header: rtp.Header{SequenceNumber: 5, Timestamp: 6}, Payload: []byte{1, 2}}
	_ = rebase.apply(p)
	if allocs := testing.AllocsPerRun(1000, func() { _ = rebase.apply(p) }); allocs != 0 {
		t.Fatalf("audio rebase allocated %v times per packet, want 0", allocs)
	}
}

func BenchmarkEgressHeaderExtensions(b *testing.B) {
	e, p := egressReuseFixture(400, make([]byte, 1000))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.packet(p)
	}
}
