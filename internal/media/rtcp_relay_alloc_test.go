package media

import (
	"slices"
	"testing"
	"time"

	"github.com/pion/rtcp"
)

// rtcpRelayTestBatch is a receiver batch with a PLI, a FIR and a NACK. The
// target dropped 100, 101, 105 and 140 from its mailbox; 102 and 300 were not
// dropped, so only the first four are relayed to the publisher.
func rtcpRelayTestBatch(t testing.TB) (*publicationTarget, []rtcp.Packet) {
	t.Helper()
	target := newTestPublicationTarget(nil)
	for _, sequence := range []uint16{100, 101, 105, 140} {
		recordTestMailboxLoss(target, sequence)
	}
	return target, []rtcp.Packet{
		&rtcp.PictureLossIndication{SenderSSRC: 10, MediaSSRC: 20},
		&rtcp.FullIntraRequest{SenderSSRC: 10, FIR: []rtcp.FIREntry{{SSRC: 20, SequenceNumber: 1}}},
		&rtcp.TransportLayerNack{SenderSSRC: 10, MediaSSRC: 20,
			Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{100, 101, 102, 105, 140, 300})},
	}
}

func TestAppendNackPairsMatchesPion(t *testing.T) {
	t.Parallel()
	cases := [][]uint16{
		{7},
		{1, 2, 3},
		{10, 26, 27, 60, 61, 62, 100},
		{0, 16, 17, 33},
		{65530, 65535, 2, 5},
	}
	var dst []rtcp.NackPair
	for _, seqs := range cases {
		want := rtcp.NackPairsFromSequenceNumbers(seqs)
		dst = appendNackPairs(dst[:0], seqs)
		if !slices.Equal(dst, want) {
			t.Fatalf("appendNackPairs(%v) = %v, want %v", seqs, dst, want)
		}
	}
}

func TestRTCPRelayScratchRoutesEachBatchOnItsOwn(t *testing.T) {
	t.Parallel()
	var scratch rtcpRelayScratch

	first := []rtcp.Packet{
		&rtcp.PictureLossIndication{SenderSSRC: 1, MediaSSRC: 2},
		&rtcp.PictureLossIndication{SenderSSRC: 3, MediaSSRC: 2},
		&rtcp.FullIntraRequest{SenderSSRC: 4, FIR: []rtcp.FIREntry{{SSRC: 5, SequenceNumber: 6}, {SSRC: 5, SequenceNumber: 7}}},
	}
	got := scratch.route(first, 99, nil, nil)
	if len(got) != 3 {
		t.Fatalf("first batch routed %d packets, want 3", len(got))
	}
	if senders := []uint32{got[0].(*rtcp.PictureLossIndication).SenderSSRC, got[1].(*rtcp.PictureLossIndication).SenderSSRC}; senders[0] != 1 || senders[1] != 3 {
		t.Fatalf("two PLIs in one batch kept senders %v, want [1 3]", senders)
	}

	second := []rtcp.Packet{
		&rtcp.FullIntraRequest{SenderSSRC: 8, FIR: []rtcp.FIREntry{{SSRC: 9, SequenceNumber: 10}}},
		&rtcp.TransportLayerNack{SenderSSRC: 11, MediaSSRC: 12, Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{20, 21, 40})},
	}
	got = scratch.route(second, 99, func(sequence uint16) bool { return sequence != 21 }, nil)
	if len(got) != 2 {
		t.Fatalf("second batch routed %d packets, want 2", len(got))
	}
	fir := got[0].(*rtcp.FullIntraRequest)
	if fir.MediaSSRC != 99 || len(fir.FIR) != 1 || fir.FIR[0] != (rtcp.FIREntry{SSRC: 99, SequenceNumber: 10}) {
		t.Fatalf("second batch FIR = %+v, want one entry rewritten to SSRC 99", fir)
	}
	nack := got[1].(*rtcp.TransportLayerNack)
	want := rtcp.NackPairsFromSequenceNumbers([]uint16{20, 40})
	if nack.MediaSSRC != 99 || !slices.Equal(nack.Nacks, want) {
		t.Fatalf("second batch NACK = %+v, want pairs %v with 21 filtered out", nack, want)
	}
}

// TestRTCPRelayScratchAllocsPerBatch pins the steady-state allocations of one
// relay batch with a PLI, a FIR and a filtered NACK. Before the scratch was
// reused a batch cost 7 allocations (about 160 bytes); now it costs none.
func TestRTCPRelayScratchAllocsPerBatch(t *testing.T) {
	// Not parallel: AllocsPerRun measures process-wide allocations.
	target, batch := rtcpRelayTestBatch(t)
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	resendable := scratch.isResendable
	allowKeyFrame := func() bool { return true }

	allocs := testing.AllocsPerRun(200, func() {
		if got := scratch.route(batch, 1234, resendable, allowKeyFrame); len(got) != 3 {
			t.Fatalf("routed %d packets, want 3", len(got))
		}
	})
	const maxAllocs = 1
	if allocs > maxAllocs {
		t.Fatalf("relay batch allocates %.1f times, want at most %d", allocs, maxAllocs)
	}
}

func BenchmarkRTCPRelayBatch(b *testing.B) {
	target, batch := rtcpRelayTestBatch(b)
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	resendable := scratch.isResendable
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		scratch.route(batch, 1234, resendable, nil)
	}
}
