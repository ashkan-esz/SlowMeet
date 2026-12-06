package media

import (
	"testing"
	"time"
)

// The forwarded-loss window counts the publisher's sequence numbers the SFU
// did not forward, which is what a receiver on a perfect downlink sees as
// lost (B1).
func TestForwardLossMeasuresUnforwardedSequences(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_800_000_000, 0)
	var loss forwardLoss
	if _, _, ok := loss.lossTenths(); ok {
		t.Fatal("a measurement was reported before any window completed")
	}

	// Window 1: 100 sequences, all forwarded.
	base := uint16(65_500)
	at := start
	for offset := uint16(0); offset < 100; offset++ {
		loss.observe(base+offset, at)
		at = at.Add(5 * time.Millisecond)
	}
	// Window 2 starts across the wrap: every tenth sequence skipped, as for a
	// frame the SFU never forwarded, plus one late packet from window 1.
	at = start.Add(forwardLossWindow)
	loss.observe(base+100, at) // closes window 1
	if loss10, packets, ok := loss.lossTenths(); !ok || loss10 != 0 || packets != 100 {
		t.Fatalf("clean window = loss10 %d over %d packets (ok %t), want 0 over 100", loss10, packets, ok)
	}
	for offset := uint16(101); offset < 200; offset++ {
		if offset%10 == 0 {
			continue
		}
		loss.observe(base+offset, at)
		if offset == 150 {
			loss.observe(base+50, at) // late, from the previous window
		}
	}
	loss.observe(base+200, start.Add(2*forwardLossWindow)) // closes window 2
	loss10, packets, ok := loss.lossTenths()
	// Span 100..199 is 100 sequences: the one that opened the window and 90
	// more were forwarded, 9 skipped (110, 120, ... 190): 9 % lost. The late
	// packet from window 1 is not counted.
	if !ok || packets != 91 {
		t.Fatalf("gapped window forwarded %d packets (ok %t), want 91", packets, ok)
	}
	if loss10 != 90 {
		t.Fatalf("gapped window loss = %d tenths of a percent, want 90", loss10)
	}
}

// edgeGapStream forwards 50 packets 20 ms apart, numbered from base, leaves
// gap sequence numbers out and forwards the next one silence after the last.
// That packet is the first at least one window after the stream began, so the
// gap lies on the edge between two windows.
type edgeGapStream struct {
	loss   forwardLoss
	start  time.Time
	base   uint16
	resume time.Time // when the packet that ends the gap is forwarded
	next   uint16    // its sequence number
}

const (
	edgeGapPackets = 50
	edgeGapSpacing = 20 * time.Millisecond
)

func newEdgeGapStream(base, gap uint16, silence time.Duration) *edgeGapStream {
	stream := &edgeGapStream{start: time.Unix(1_800_000_000, 0), base: base}
	last := stream.start
	for index := 0; index < edgeGapPackets; index++ {
		last = stream.start.Add(time.Duration(index) * edgeGapSpacing)
		stream.loss.observe(base+uint16(index), last)
	}
	stream.resume = last.Add(silence)
	stream.next = base + edgeGapPackets + gap
	return stream
}

// skipGap notes every sequence number of the gap as one the publication was
// not asked to forward.
func (stream *edgeGapStream) skipGap() {
	for sequence := stream.base + edgeGapPackets; sequence != stream.next; sequence++ {
		stream.loss.skip(sequence)
	}
}

// forward sends the in-order packets from the first one after the gap on,
// 20 ms apart, until one is due at or after until.
func (stream *edgeGapStream) forward(until time.Duration) {
	for stream.resume.Sub(stream.start) < until {
		stream.loss.observe(stream.next, stream.resume)
		stream.next++
		stream.resume = stream.resume.Add(edgeGapSpacing)
	}
}

// A burst of unforwarded packets that falls on the edge between two windows
// belongs to the window it opens. The closed window's span ended at its last
// packet and the new one's began at the packet after the burst, so neither
// expected the sequence numbers in between: 15 of 115 packets were never
// forwarded and both windows read 0 %, and the receivers charged the burst to
// their own links.
func TestForwardLossCountsGapOnWindowEdge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		base    uint16
		gap     uint16
		silence time.Duration // between the packets on either side of the gap
		skipped bool          // the gap was not to be forwarded
		want    int           // loss10 of the window the gap opens
	}{
		{name: "clean stream", base: 1000, gap: 0, silence: edgeGapSpacing, want: 0},
		// 15 unforwarded and 50 forwarded: 15/65.
		{name: "burst across the edge", base: 1000, gap: 15, silence: 300 * time.Millisecond, want: 230},
		// The same burst with sequence 65535 and 0 inside it.
		{name: "burst across the edge and the sequence wrap", base: 65479, gap: 15, silence: 300 * time.Millisecond, want: 230},
		// 48/98.
		{name: "silence just short of a window", base: 1000, gap: 48, silence: forwardLossWindow - edgeGapSpacing, want: 489},
		// An outage is loss however long it lasts: 49/99 and 250/300.
		{name: "outage of a whole window", base: 1000, gap: 49, silence: forwardLossWindow, want: 494},
		{name: "outage of five seconds", base: 1000, gap: 250, silence: 5 * time.Second, want: 833},
		// What nobody was to be sent nobody lost.
		{name: "a moment without a receiver", base: 1000, gap: 15, silence: 300 * time.Millisecond, skipped: true, want: 0},
		{name: "five seconds without a receiver", base: 1000, gap: 250, silence: 5 * time.Second, skipped: true, want: 0},
		{name: "without a receiver across the sequence wrap", base: 65479, gap: 250, silence: 5 * time.Second, skipped: true, want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stream := newEdgeGapStream(test.base, test.gap, test.silence)
			if test.skipped {
				stream.skipGap()
			}
			opened := stream.resume.Sub(stream.start)
			stream.forward(opened + edgeGapSpacing) // the packet that ends the gap
			loss10, packets, ok := stream.loss.lossTenths()
			switch {
			case test.silence >= forwardStaleAfter && test.skipped:
				// The window before a silence of forwardStaleAfter says
				// nothing of the stream that is back, and one packet does not
				// either.
				if ok {
					t.Fatalf("at the edge after %v without a receiver = loss10 %d over %d packets, want no measurement",
						test.silence, loss10, packets)
				}
			case test.silence >= forwardStaleAfter:
				// The outage is reported with the packet that ends it: the
				// receivers count it with that packet too.
				if want := int(test.gap) * 1000 / (int(test.gap) + 1); !ok || loss10 != want {
					t.Fatalf("at the edge after an outage of %v = loss10 %d (ok %t), want %d at once",
						test.silence, loss10, ok, want)
				}
			default:
				// One packet says nothing yet about the window it opens: with
				// the gap before it, it alone would read 15/16.
				if !ok || loss10 != 0 || packets != edgeGapPackets {
					t.Fatalf("at the edge = loss10 %d over %d packets (ok %t), want the clean closed window's 0 over %d",
						loss10, packets, ok, edgeGapPackets)
				}
			}
			// The window in progress shows the gap within forwardPartialInterval.
			stream.forward(opened + forwardPartialInterval + edgeGapSpacing)
			if loss10, _, _ := stream.loss.lossTenths(); loss10 < test.want || (test.want == 0 && loss10 != 0) {
				t.Fatalf("window in progress = loss10 %d, want at least the whole window's %d", loss10, test.want)
			}
			stream.forward(opened + forwardLossWindow + edgeGapSpacing) // closes the window the gap opened
			if loss10, packets, ok := stream.loss.lossTenths(); !ok || loss10 != test.want || packets != edgeGapPackets {
				t.Fatalf("window after the gap = loss10 %d over %d packets (ok %t), want %d over %d",
					loss10, packets, ok, test.want, edgeGapPackets)
			}
		})
	}
}

// Late packets around a gap on a window edge: a resend of a packet from the
// gap that is forwarded in the new window was forwarded, and counts there;
// one from before the gap belongs to the window already closed.
func TestForwardLossLatePacketsAroundEdgeGap(t *testing.T) {
	t.Parallel()
	gapPackets := func(times int) []uint16 {
		var sequences []uint16
		for repeat := 0; repeat < times; repeat++ {
			for sequence := uint16(1050); sequence < 1065; sequence++ {
				sequences = append(sequences, sequence)
			}
		}
		return sequences
	}
	tests := []struct {
		name    string
		gap     uint16
		silence time.Duration
		skipped bool // the gap was not to be forwarded
		// lateBefore are forwarded 100 ms before the packet that ends the gap,
		// lateAfter 10 ms after it.
		lateBefore  []uint16
		lateAfter   []uint16
		want        int
		wantPackets int64
	}{
		// 14 of 65 still missing.
		{name: "one packet of the gap resent", gap: 15, silence: 300 * time.Millisecond,
			lateAfter: []uint16{1055}, want: 215, wantPackets: 51},
		{name: "the whole gap resent", gap: 15, silence: 300 * time.Millisecond,
			lateAfter: gapPackets(1), want: 0, wantPackets: 65},
		// More forwarded than the span holds must not read as negative loss.
		{name: "the whole gap resent twice", gap: 15, silence: 300 * time.Millisecond,
			lateAfter: gapPackets(2), want: 0, wantPackets: 80},
		{name: "a packet from before the gap", gap: 15, silence: 300 * time.Millisecond,
			lateAfter: []uint16{1010}, want: 230, wantPackets: 50},
		// A late packet is the first one after the window's second has passed:
		// it must not open the window, and the gap is still counted.
		{name: "a late packet before the gap ends", gap: 15, silence: 300 * time.Millisecond,
			lateBefore: []uint16{1010}, want: 230, wantPackets: 50},
		// A late packet forwarded when the receivers are back does not use up
		// the note that the gap was not to be forwarded: the first packet
		// newer than the gap does.
		{name: "a late packet after five seconds without a receiver", gap: 250, silence: 5 * time.Second, skipped: true,
			lateBefore: []uint16{1010}, want: 0, wantPackets: 50},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stream := newEdgeGapStream(1000, test.gap, test.silence)
			if test.skipped {
				stream.skipGap()
			}
			opened := stream.resume.Sub(stream.start)
			for _, sequence := range test.lateBefore {
				stream.loss.observe(sequence, stream.resume.Add(-100*time.Millisecond))
			}
			stream.forward(opened + edgeGapSpacing)
			for _, sequence := range test.lateAfter {
				stream.loss.observe(sequence, stream.start.Add(opened+10*time.Millisecond))
			}
			stream.forward(opened + forwardLossWindow + edgeGapSpacing)
			if loss10, packets, ok := stream.loss.lossTenths(); !ok || loss10 != test.want || packets != test.wantPackets {
				t.Fatalf("window after the gap = loss10 %d over %d packets (ok %t), want %d over %d",
					loss10, packets, ok, test.want, test.wantPackets)
			}
		})
	}
}

func TestRouterForwardLossPicksAudioAndBusiestCameraLayer(t *testing.T) {
	t.Parallel()
	router := NewRouter()
	add := func(key string, role SourceRole, layer string, loss10, packets int64) {
		pub := &publication{key: key, sourceID: "p", role: role, layer: layer}
		pub.forwardLoss.result.Store(packets<<32 | loss10)
		router.pubs[key] = pub
	}
	if audio, video := router.ForwardLoss("p"); audio != -1 || video != -1 {
		t.Fatalf("no publications = audio %d video %d, want -1 and -1", audio, video)
	}
	add("p/audio", SourceRoleAudio, "", 80, 50)
	add("p/camera/low", SourceRoleCamera, "low", 300, 20)
	add("p/camera/medium", SourceRoleCamera, "medium", 120, 90)
	if audio, video := router.ForwardLoss("p"); audio != 80 || video != 120 {
		t.Fatalf("forward loss = audio %d video %d, want 80 and the busiest layer's 120", audio, video)
	}
}

// The window in progress is reported before it closes, so a sender's new
// loss reaches receivers while their own samples already show it: with
// completed windows only, the newest one held just the start of an
// impairment and the receiver charged the rest to its own link.
func TestForwardLossReportsWindowInProgress(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_800_000_000, 0)
	var loss forwardLoss
	// A clean completed window first.
	at := start
	sequence := uint16(0)
	for ; sequence < 50; sequence++ {
		loss.observe(sequence, at)
		at = at.Add(20 * time.Millisecond)
	}
	at = start.Add(forwardLossWindow)
	loss.observe(sequence, at) // closes the clean window, opens the next
	sequence++
	if loss10, _, _ := loss.lossTenths(); loss10 != 0 {
		t.Fatalf("clean window loss = %d, want 0", loss10)
	}

	// The next window loses every other sequence. Before forwardPartialInterval
	// has passed nothing of it is reported.
	windowStart := at
	observeHalf := func(until time.Duration) {
		for at.Sub(windowStart) < until {
			at = at.Add(20 * time.Millisecond)
			loss.observe(sequence+1, at) // sequence itself is never forwarded
			sequence += 2
		}
	}
	observeHalf(forwardPartialInterval - 30*time.Millisecond)
	if loss10, _, _ := loss.lossTenths(); loss10 != 0 {
		t.Fatalf("loss reported %d before the window in progress was published", loss10)
	}
	observeHalf(forwardPartialInterval + 30*time.Millisecond)
	loss10, packets, ok := loss.lossTenths()
	if !ok || loss10 < 400 {
		t.Fatalf("window in progress = loss10 %d (ok %t), want about 500 before the window closes", loss10, ok)
	}
	if packets != 50 {
		t.Fatalf("packet count = %d, want the last complete window's 50", packets)
	}

	// Too few sequences in a new window are not reported on their own.
	var short forwardLoss
	short.observe(0, start)
	short.observe(5, start.Add(forwardPartialInterval+time.Millisecond))
	if _, _, ok := short.lossTenths(); ok {
		t.Fatal("a window in progress spanning fewer than forwardPartialMinPackets sequences was reported")
	}
}
