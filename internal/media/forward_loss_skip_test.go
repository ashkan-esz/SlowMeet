package media

import (
	"testing"
	"time"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// The forwarded-loss meter counts every sequence number between two forwarded
// packets as not forwarded. The tests in this file are about the stretches a
// publication is not asked to forward at all: the router must say so (skip),
// or the receiver that comes back finds the whole stretch reported as loss.

// windowLoss is the loss of the meter's window in progress and how many
// sequence numbers it expects. It reads what only the forwarding goroutine
// writes, so that goroutine must have stopped.
func windowLoss(t *testing.T, loss *forwardLoss) (loss10, expected int64) {
	t.Helper()
	value, ok := loss.windowValue()
	if !ok {
		t.Fatal("the window in progress has no measurement")
	}
	return value & 0xffffffff, loss.maxExt - loss.firstExt + 1
}

// The note is used up by the packet that ends the skipped stretch: what is
// not forwarded after it is loss again.
func TestForwardLossCountsLossAfterASkippedStretch(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	forward := func(sequence uint16) {
		loss.observe(sequence, now)
		now = now.Add(20 * time.Millisecond)
	}
	for sequence := uint16(0); sequence < 10; sequence++ {
		forward(sequence)
	}
	for sequence := uint16(10); sequence < 300; sequence++ {
		loss.skip(sequence)
	}
	for sequence := uint16(300); sequence < 310; sequence++ {
		forward(sequence)
	}
	if loss10, expected := windowLoss(t, &loss); loss10 != 0 || expected != 20 {
		t.Fatalf("after a skipped stretch = loss10 %d over %d sequence numbers, want 0 over 20", loss10, expected)
	}
	// Five more are missing with the receivers there: 5 of 35.
	for sequence := uint16(315); sequence < 325; sequence++ {
		forward(sequence)
	}
	if loss10, expected := windowLoss(t, &loss); loss10 != 142 || expected != 35 {
		t.Fatalf("a gap after the skipped stretch = loss10 %d over %d sequence numbers, want 142 over 35", loss10, expected)
	}
}

// What was to be forwarded once the receivers were back, and was not, is loss:
// the count carries on from the last packet noted as skipped, not from the
// first one forwarded.
func TestForwardLossCountsWhatIsMissingBehindASkippedStretch(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	forward := func(sequence uint16) {
		loss.observe(sequence, now)
		now = now.Add(20 * time.Millisecond)
	}
	for sequence := uint16(0); sequence < 10; sequence++ {
		forward(sequence)
	}
	for sequence := uint16(10); sequence < 300; sequence++ {
		loss.skip(sequence)
	}
	// 300 to 304 were not noted as skipped and never came: 5 of 25.
	for sequence := uint16(305); sequence < 315; sequence++ {
		forward(sequence)
	}
	if loss10, expected := windowLoss(t, &loss); loss10 != 200 || expected != 25 {
		t.Fatalf("a gap behind the skipped stretch = loss10 %d over %d sequence numbers, want 200 over 25", loss10, expected)
	}
}

// With uplink loss the SFU asks for a packet again whether or not anyone
// receives the stream, and the resend of a packet from inside the stretch can
// be the first thing forwarded when a receiver is back. It is not the stream's
// next packet: taken for it, the note was used up and everything between the
// resend and the next frame read as loss, 16 of 23 in the run that showed it.
func TestForwardLossResendFromASkippedStretchDoesNotEndIt(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	forward := func(sequence uint16) {
		loss.observe(sequence, now)
		now = now.Add(20 * time.Millisecond)
	}
	for sequence := uint16(100); sequence < 120; sequence++ {
		forward(sequence)
	}
	for sequence := uint16(120); sequence < 150; sequence++ {
		if sequence != 133 { // lost on the way to the SFU
			loss.skip(sequence)
		}
	}
	forward(133) // its resend, with a receiver there again
	for sequence := uint16(150); sequence < 153; sequence++ {
		forward(sequence)
	}
	if loss10, expected := windowLoss(t, &loss); loss10 != 0 || expected != 23 {
		t.Fatalf("with a resend from the skipped stretch first = loss10 %d over %d sequence numbers, want 0 over 23",
			loss10, expected)
	}
	// Counted, it would stand in for a packet the receivers do miss later.
	if loss.count != 23 {
		t.Fatalf("forwarded packets counted = %d, want 23: the resend belongs to no window", loss.count)
	}
}

// A note left before the first forwarded packet has nothing to bridge and
// must not hide a gap straight after that packet.
func TestForwardLossSkipBeforeTheFirstPacketHidesNothing(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	for sequence := uint16(40); sequence < 50; sequence++ {
		loss.skip(sequence)
	}
	for _, sequence := range []uint16{50, 60, 61, 62, 63, 64, 65, 66, 67, 68} {
		loss.observe(sequence, now)
		now = now.Add(20 * time.Millisecond)
	}
	// 9 of 19.
	if loss10, expected := windowLoss(t, &loss); loss10 != 473 || expected != 19 {
		t.Fatalf("a gap after the first packet = loss10 %d over %d sequence numbers, want 473 over 19", loss10, expected)
	}
}

// A publication nobody is subscribed to for minutes runs on by more than half
// the sequence space, which seen from the last forwarded packet reads as
// backwards. Every packet after the stretch was taken for a late one until
// the numbers came round, 25 537 packets later in a run at 50 packets a
// second: the meter stood still for eight and a half minutes and reported its
// figure of before the stretch as current.
func TestForwardLossGoesOnAfterAStretchOfHalfTheSequenceSpace(t *testing.T) {
	t.Parallel()
	for _, advance := range []int{30000, 32768, 40000, 64511, 64600, 65535, 70000, 140000} {
		var loss forwardLoss
		now := time.Unix(1_800_000_000, 0)
		// A second and a half with one packet in ten not forwarded.
		sequence := uint16(100)
		for index := 0; index < 75; index++ {
			if index%10 != 5 {
				loss.observe(sequence, now)
			}
			sequence++
			now = now.Add(20 * time.Millisecond)
		}
		if loss10, _, ok := loss.lossTenths(); !ok || loss10 == 0 {
			t.Fatalf("advance %d: before the stretch = loss10 %d (ok %t), want the loss of one in ten", advance, loss10, ok)
		}
		for index := 0; index < advance; index++ {
			loss.skip(sequence)
			sequence++
		}
		now = now.Add(time.Duration(advance) * 20 * time.Millisecond)
		// The receivers are back and the stream is clean.
		for index := 0; index < 20; index++ {
			loss.observe(sequence, now)
			sequence++
			now = now.Add(20 * time.Millisecond)
		}
		// The window in progress is published every 250 ms: 14 packets by now.
		if loss10, packets, ok := loss.lossTenths(); !ok || loss10 != 0 || packets != 14 {
			t.Errorf("advance %d: 400 ms after the stretch = loss10 %d over %d packets (ok %t), want the new run's 0 over 14",
				advance, loss10, packets, ok)
		}
	}
}

// A window left open when the last receiver went away must not be handed to
// the one that comes back. After an outage the window that holds the gap reads
// 90 %; every receiver caps that sender's camera at low on it and leaves the
// layer, the window stays open, and whoever returned minutes later was given
// the 90 % again as the last complete window, with nothing lost.
func TestForwardLossDropsWhatItHeldBeforeALongSilence(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		skipped bool
		// wantAfter is the loss of the first window after the silence.
		wantAfter int
	}{
		// What was not forwarded during an outage is that window's loss:
		// 500 of 550.
		{name: "outage", wantAfter: 909},
		{name: "nobody subscribed", skipped: true, wantAfter: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var loss forwardLoss
			now := time.Unix(1_800_000_000, 0)
			sequence := uint16(0)
			forward := func(packets int) {
				for index := 0; index < packets; index++ {
					loss.observe(sequence, now)
					sequence++
					now = now.Add(20 * time.Millisecond)
				}
			}
			forward(50)
			// A second window that opens with 30 not forwarded and is left
			// open: 30 of 50 by its end, more while it is young.
			sequence += 30
			now = now.Add(600 * time.Millisecond)
			forward(20)
			if loss10, _, ok := loss.lossTenths(); !ok || loss10 < 600 {
				t.Fatalf("the window left open = loss10 %d (ok %t), want 600 or more", loss10, ok)
			}
			for index := 0; index < 500; index++ {
				if test.skipped {
					loss.skip(sequence)
				}
				sequence++
			}
			now = now.Add(10 * time.Second)
			forward(1)
			loss10, packets, ok := loss.lossTenths()
			if test.skipped && ok {
				t.Fatalf("with the first packet after ten seconds without a receiver = loss10 %d over %d packets, want no measurement",
					loss10, packets)
			}
			// The outage is said at once, 500 of 501; the 60 % of the window
			// left open is not.
			if !test.skipped && (!ok || loss10 != 998) {
				t.Fatalf("with the first packet after the outage = loss10 %d (ok %t), want 998", loss10, ok)
			}
			forward(50) // the last of them closes the window the silence ended in
			if loss10, packets, ok := loss.lossTenths(); !ok || loss10 != test.wantAfter || packets != 50 {
				t.Fatalf("first window after the silence = loss10 %d over %d packets (ok %t), want %d over 50",
					loss10, packets, ok, test.wantAfter)
			}
		})
	}
}

// Audio nobody is subscribed to, and audio of a paused publication, is not
// forwarded while its sequence numbers run on. The subscriber that arrives
// must not find those numbers counted as loss.
func TestAudioNobodyWasSentIsNotForwardedLoss(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// away and back take the publication out of forwarding and put it back.
		away func(router *Router, pub *publication)
		back func(router *Router, pub *publication)
	}{
		{
			name: "no subscriber",
			away: func(router *Router, pub *publication) {
				router.mu.Lock()
				delete(pub.tracks, "a")
				router.mu.Unlock()
			},
			back: func(router *Router, pub *publication) {
				router.mu.Lock()
				pub.tracks["b"] = newPublicationTarget(nil, 512)
				router.mu.Unlock()
			},
		},
		{
			name: "paused",
			away: func(_ *Router, pub *publication) { pub.paused.Store(true) },
			back: func(_ *Router, pub *publication) { pub.paused.Store(false) },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := NewRouter()
			pub := &publication{
				key: "p:audio", sourceID: "p", role: SourceRoleAudio,
				codec:  pion.RTPCodecCapability{MimeType: pion.MimeTypeOpus, ClockRate: 48000},
				tracks: map[string]*publicationTarget{"a": newPublicationTarget(nil, 512)},
			}
			send := func(from, to uint16) {
				for sequence := from; sequence < to; sequence++ {
					router.forwardAudioPacket(pub, &rtp.Packet{
						Header:  rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: uint32(sequence) * 960},
						Payload: make([]byte, 60),
					})
				}
			}
			send(0, 20)
			test.away(router, pub)
			send(20, 320)
			if !pub.forwardLoss.skipped {
				t.Fatal("the meter was not told that the packets were not to be forwarded")
			}
			test.back(router, pub)
			send(320, 340)
			// The 300 in between were nobody's loss: 40 expected, 40 forwarded.
			// The test runs in far less than a window; had an edge fallen in
			// it, the window would expect fewer, never the 300.
			if loss10, expected := windowLoss(t, &pub.forwardLoss); loss10 != 0 || expected > 40 {
				t.Fatalf("after the stretch nobody was sent = loss10 %d over %d sequence numbers, want 0 over at most 40",
					loss10, expected)
			}
		})
	}
}

// A resend from inside a stretch nobody was sent says nothing about the
// stream now. Taken as a sign of life, it put the layer's figure of before
// the stretch back in the report for two seconds: 26.6 % in the run that
// showed it, for a layer whose receiver had only just come back.
func TestForwardLossResendFromASkippedStretchIsNoSignOfLife(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	for sequence := uint16(0); sequence < 20; sequence++ {
		loss.observe(sequence, now)
		now = now.Add(20 * time.Millisecond)
	}
	last := loss.lastObserved.Load()
	for sequence := uint16(20); sequence < 120; sequence++ {
		loss.skip(sequence)
	}
	now = now.Add(5 * time.Second)
	loss.observe(90, now)
	if got := loss.lastObserved.Load(); got != last {
		t.Fatalf("a resend from the skipped stretch moved the last forwarded packet's time by %v",
			time.Duration(got-last))
	}
	if forwardLayerLive(loss.lastObserved.Load(), now) {
		t.Fatal("a layer with nothing forwarded for five seconds but a resend from the skipped stretch is reported as live")
	}
}

// A late packet that the pacer finds nobody for begins no stretch: the stream
// has receivers again by the next packet, and the note would make the meter
// ignore a resend they do get.
func TestForwardLossLatePacketToNobodyBeginsNoStretch(t *testing.T) {
	t.Parallel()
	var loss forwardLoss
	now := time.Unix(1_800_000_000, 0)
	for sequence := uint16(0); sequence < 20; sequence++ {
		if sequence != 10 {
			loss.observe(sequence, now)
		}
		now = now.Add(20 * time.Millisecond)
	}
	loss.skip(5)
	if loss.skipped {
		t.Fatal("a packet behind the last forwarded one began a stretch that was not to be forwarded")
	}
	loss.observe(10, now) // the resend of the one that was missing
	if loss10, expected := windowLoss(t, &loss); loss10 != 0 || expected != 20 {
		t.Fatalf("with the missing packet resent = loss10 %d over %d sequence numbers, want 0 over 20", loss10, expected)
	}
}

// A repair is one packet sent again to the receivers that missed it. When none
// of them wants it any more the pacer has nobody for it, which is not a
// stretch of the stream that nobody was to get: noted as one, it would hide
// the packets the receivers miss next.
func TestRepairNobodyNeededIsNotAStretchNobodyWasSent(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	viewer := feed.subscribe("a")
	frame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(frame...)
	feed.runPacer(t, func() bool { return len(viewer.pending) == 3 })

	// The repair's packet is ahead of the last one forwarded (102), so the
	// meter would start a stretch for it unless the router says nobody was
	// left to want it. A resend of 101 would be behind 102 and never reach
	// the stretch logic, so the test could not tell the guard is missing.
	ahead := vp8TestFrame(12_000, 103, 1, false)
	left := newPublicationTarget(nil, targetVideoQueueDepth)
	feed.frames <- videoFrame{single: ahead[0], repairTargets: []*publicationTarget{left}}
	feed.runPacer(t, feed.queueEmpty)
	if feed.pub.forwardLoss.skipped {
		t.Fatal("a repair nobody needed was noted as a stretch that was not to be forwarded")
	}
}

// The same for video, where the pacer finds the receivers: frames it takes
// while the publication has none are thrown away, and the viewer who
// subscribes next must not find them counted as loss.
func TestVideoNobodyWasSentIsNotForwardedLoss(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	first := feed.subscribe("a")
	feed.arrive(vp8TestFrame(9_000, 100, 3, true)...)
	feed.runPacer(t, func() bool { return len(first.pending) == 3 })

	feed.router.mu.Lock()
	delete(feed.pub.tracks, "a")
	delete(feed.pub.senders, "a")
	feed.router.mu.Unlock()
	feed.arrive(vp8TestFrame(18_000, 103, 3, false)...)
	feed.arrive(vp8TestFrame(27_000, 106, 3, false)...)
	feed.runPacer(t, feed.queueEmpty)
	if !feed.pub.forwardLoss.skipped {
		t.Fatal("the meter was not told that the frames went to nobody")
	}

	second := feed.subscribe("b")
	feed.arrive(vp8TestFrame(36_000, 109, 3, true)...)
	feed.runPacer(t, func() bool { return len(second.pending) == 3 })
	// Six packets went to nobody: 6 expected and forwarded, not 6 of 12 lost.
	if loss10, expected := windowLoss(t, &feed.pub.forwardLoss); loss10 != 0 || expected > 6 {
		t.Fatalf("after frames that went to nobody = loss10 %d over %d sequence numbers, want 0 over at most 6",
			loss10, expected)
	}
}
