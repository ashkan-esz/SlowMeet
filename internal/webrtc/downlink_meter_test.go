package webrtc

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtcp"
)

// downlinkRun sends count packets from first, 5 ms apart, and feeds the meter
// the transport-cc feedback pion's own generator builds for those that
// arrive, every 100 ms of send time. arrive returns a packet's one-way delay,
// or false when the downlink drops it. It returns the meter's clock at the
// last feedback.
func downlinkRun(t *testing.T, meter *downlinkMeter, first uint16, count int, arrive func(index int) (time.Duration, bool)) time.Time {
	t.Helper()
	recorder := twcc.NewRecorder(1)
	const spacing = 5 * time.Millisecond
	var now time.Time
	flush := func(at time.Time) {
		for _, packet := range recorder.BuildFeedbackPacket() {
			meter.onFeedback(packet.(*rtcp.TransportLayerCC), at)
		}
		now = at
	}
	for index := 0; index < count; index++ {
		sequence := first + uint16(index)
		sentAt := meter.start.Add(time.Duration(index) * spacing)
		meter.recordSent(sequence, sentAt)
		if delay, ok := arrive(index); ok {
			recorder.Record(2, sequence, sentAt.Add(delay).Sub(meter.start).Microseconds()+1_000_000)
		}
		if (index+1)%20 == 0 {
			flush(sentAt.Add(30 * time.Millisecond))
		}
	}
	flush(meter.start.Add(time.Duration(count)*spacing + 30*time.Millisecond))
	return now
}

func TestDownlinkMeterMeasuresLossAndJitterFromFeedback(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                 string
		first                uint16
		arrive               func(int) (time.Duration, bool)
		minLoss10, maxLoss10 int
		minJitter, maxJitter int
	}{
		{name: "clean link", arrive: func(int) (time.Duration, bool) { return 20 * time.Millisecond, true }},
		{name: "12 percent loss", arrive: func(index int) (time.Duration, bool) {
			// 3 of every 25 packets, spread out: 12 %.
			return 20 * time.Millisecond, index%25 != 3 && index%25 != 11 && index%25 != 19
		}, minLoss10: 110, maxLoss10: 130},
		{name: "10 ms of alternating queueing", arrive: func(index int) (time.Duration, bool) {
			return 20*time.Millisecond + time.Duration(index%2)*10*time.Millisecond, true
		}, minJitter: 8, maxJitter: 10},
		{name: "sequence wrap", first: 65500, arrive: func(index int) (time.Duration, bool) {
			return 20 * time.Millisecond, index%10 != 0
		}, minLoss10: 100, maxLoss10: 100},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			meter := newDownlinkMeter()
			now := downlinkRun(t, meter, test.first, 600, test.arrive)
			loss10, jitterMs, packets, ok := meter.quality(now)
			if !ok {
				t.Fatal("no measurement after 3 s of feedback")
			}
			if packets < downlinkMinPackets {
				t.Fatalf("measured %d packets", packets)
			}
			if loss10 < test.minLoss10 || loss10 > test.maxLoss10 {
				t.Fatalf("loss %d tenths, want %d-%d", loss10, test.minLoss10, test.maxLoss10)
			}
			if jitterMs < test.minJitter || jitterMs > test.maxJitter {
				t.Fatalf("jitter %d ms, want %d-%d", jitterMs, test.minJitter, test.maxJitter)
			}
			if _, _, _, ok := meter.quality(now.Add(3 * time.Second)); ok {
				t.Fatal("a measurement without feedback for 3 s is still reported")
			}
		})
	}
}

// Feedback about sequence numbers the meter never sent (another transport's,
// or older than the ring) is not a measurement.
func TestDownlinkMeterIgnoresUnknownSequenceNumbers(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	recorder := twcc.NewRecorder(1)
	for sequence := uint16(0); sequence < 100; sequence += 2 {
		recorder.Record(2, sequence, int64(sequence)*5000)
	}
	now := meter.start.Add(time.Second)
	for _, packet := range recorder.BuildFeedbackPacket() {
		meter.onFeedback(packet.(*rtcp.TransportLayerCC), now)
	}
	later := now.Add(1100 * time.Millisecond)
	meter.onFeedback(&rtcp.TransportLayerCC{BaseSequenceNumber: 500, PacketStatusCount: 1, FbPktCount: 9,
		PacketChunks: []rtcp.PacketStatusChunk{&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: 1}}},
		later)
	if loss10, _, packets, ok := meter.quality(later); ok {
		t.Fatalf("measured %d tenths over %d packets that were never sent", loss10, packets)
	}
}

// A packet first reported missing and then reported received arrived late; a
// duplicate of one feedback (delivered to two senders' readers) counts once.
func TestDownlinkMeterCorrectsLateArrivalsAndSkipsDuplicates(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	for sequence := uint16(0); sequence < 40; sequence++ {
		meter.recordSent(sequence, meter.start.Add(time.Duration(sequence)*time.Millisecond))
	}
	received := func(count uint16) *rtcp.RunLengthChunk {
		return &rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketReceivedSmallDelta, RunLength: count}
	}
	deltas := func(count int) []*rtcp.RecvDelta {
		list := make([]*rtcp.RecvDelta, count)
		for index := range list {
			list[index] = &rtcp.RecvDelta{Type: rtcp.TypeTCCPacketReceivedSmallDelta, Delta: 1000}
		}
		return list
	}
	counts := func() (int, int) {
		meter.mu.Lock()
		defer meter.mu.Unlock()
		return meter.windowLost, meter.windowReceived
	}
	now := meter.start.Add(100 * time.Millisecond)
	// Sequences 0-19 arrive, 20-24 are reported missing, 25-39 arrive.
	first := &rtcp.TransportLayerCC{BaseSequenceNumber: 0, PacketStatusCount: 40, FbPktCount: 0, ReferenceTime: 10,
		PacketChunks: []rtcp.PacketStatusChunk{received(20),
			&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: 5}, received(15)},
		RecvDeltas: deltas(35)}
	meter.onFeedback(first, now)
	meter.onFeedback(first, now)
	if lost, got := counts(); lost != 5 || got != 35 {
		t.Fatalf("after a duplicated feedback: %d lost, %d received, want 5 and 35", lost, got)
	}
	// Then 20-24 are reported received after all.
	late := &rtcp.TransportLayerCC{BaseSequenceNumber: 20, PacketStatusCount: 5, FbPktCount: 1, ReferenceTime: 11,
		PacketChunks: []rtcp.PacketStatusChunk{received(5)}, RecvDeltas: deltas(5)}
	meter.onFeedback(late, now.Add(50*time.Millisecond))
	if lost, got := counts(); lost != 0 || got != 40 {
		t.Fatalf("after the late arrivals: %d lost, %d received, want 0 and 40", lost, got)
	}
}

// The two windows are compared measure by measure: a complete window that
// lost nothing but queued must not be hidden by a window in progress that
// lost a little and did not, and a window under downlinkMinPackets counts
// for nothing.
func TestDownlinkMeterReportsTheWorseOfEachMeasure(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                      string
		result, partial           uint64
		loss10, jitterMs, packets int
		ok                        bool
	}{
		{name: "queue in the complete window, loss in the partial",
			result:  packDownlink(0, 200, 80_000),
			partial: packDownlink(1, 99, 5_000),
			loss10:  10, jitterMs: 80, packets: 200, ok: true},
		{name: "loss in the complete window, queue in the partial",
			result:  packDownlink(30, 170, 2_000),
			partial: packDownlink(0, 60, 40_000),
			loss10:  150, jitterMs: 40, packets: 200, ok: true},
		{name: "a partial too small to count",
			result:  packDownlink(0, 200, 3_000),
			partial: packDownlink(10, 5, 90_000),
			loss10:  0, jitterMs: 3, packets: 200, ok: true},
		{name: "neither window large enough",
			result:  packDownlink(1, 10, 3_000),
			partial: 0},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			meter := newDownlinkMeter()
			now := meter.start.Add(time.Second)
			meter.lastFeedback = now
			meter.result.Store(test.result)
			meter.partial.Store(test.partial)
			loss10, jitterMs, packets, ok := meter.quality(now)
			if ok != test.ok || loss10 != test.loss10 || jitterMs != test.jitterMs || packets != test.packets {
				t.Fatalf("quality = %d tenths, %d ms, %d packets, ok %v; want %d, %d, %d, %v",
					loss10, jitterMs, packets, ok, test.loss10, test.jitterMs, test.packets, test.ok)
			}
		})
	}
}

// downlinkBatch sends 20 packets from first, 5 ms apart, the last of them
// 30 ms before at, and feeds the meter at at (both counted from the meter's
// start) the transport-cc feedback recorder builds for those that arrive.
// arrive is as for downlinkRun, over the batch's own 20 packets. Where
// downlinkRun keeps one rhythm from the meter's start, this puts each
// feedback at a time the test chooses. The recorder reports every sequence
// number since its last feedback, so one recorder must be given consecutive
// batches. It returns the meter's clock at the feedback.
func downlinkBatch(t *testing.T, meter *downlinkMeter, recorder *twcc.Recorder, first uint16, at time.Duration, arrive func(index int) (time.Duration, bool)) time.Time {
	t.Helper()
	const count, spacing = 20, 5 * time.Millisecond
	for index := 0; index < count; index++ {
		sequence := first + uint16(index)
		sentAt := meter.start.Add(at - 30*time.Millisecond - time.Duration(count-1-index)*spacing)
		meter.recordSent(sequence, sentAt)
		if delay, ok := arrive(index); ok {
			recorder.Record(2, sequence, sentAt.Add(delay).Sub(meter.start).Microseconds()+1_000_000)
		}
	}
	packets := recorder.BuildFeedbackPacket()
	if len(packets) == 0 {
		t.Fatalf("no feedback built for the batch at %v", at)
	}
	now := meter.start.Add(at)
	for _, packet := range packets {
		meter.onFeedback(packet.(*rtcp.TransportLayerCC), now)
	}
	return now
}

// downlinkOpenWindow reads the window in progress: its number, when it began
// and what it has counted.
func downlinkOpenWindow(meter *downlinkMeter) (window uint32, start time.Time, lost, received int) {
	meter.mu.Lock()
	defer meter.mu.Unlock()
	return meter.window, meter.windowStart, meter.windowLost, meter.windowReceived
}

// A window is closed by the next feedback, however late that comes. After
// two windows without feedback quality has already stopped reporting, so the
// feedback that ends such a gap must not bring the window from before it back
// as the latest result: the participant's browser was told of a loss that was
// ten seconds old. That feedback opens the next window and is counted in it,
// and neither the old counts nor the old jitter reach it. A gap just short of
// the limit still closes its window as any late feedback does.
func TestDownlinkMeterDropsTheWindowFromBeforeAFeedbackGap(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		gap       time.Duration
		published bool
	}{
		{name: "just under two windows", gap: 2*downlinkWindow - time.Millisecond, published: true},
		{name: "two windows", gap: 2 * downlinkWindow},
		{name: "ten seconds", gap: 10 * time.Second},
	}
	// 4 of every 20 packets lost, none at the edge of a batch, and 10 ms of
	// alternating queueing: 20 % and a jitter no clean link shows.
	lossy := func(index int) (time.Duration, bool) {
		return 20*time.Millisecond + time.Duration(index%2)*10*time.Millisecond, index%5 != 2
	}
	clean := func(int) (time.Duration, bool) { return 20 * time.Millisecond, true }
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			meter := newDownlinkMeter()
			recorder := twcc.NewRecorder(1)
			first := uint16(0)
			batch := func(at time.Duration, arrive func(int) (time.Duration, bool)) time.Time {
				now := downlinkBatch(t, meter, recorder, first, at, arrive)
				first += 20
				return now
			}
			// Nine feedbacks, the last 925 ms in: one window, not yet closed.
			const lastBefore = 925 * time.Millisecond
			var now time.Time
			for at := 125 * time.Millisecond; at <= lastBefore; at += 100 * time.Millisecond {
				now = batch(at, lossy)
			}
			loss10, jitterMs, packets, ok := meter.quality(now)
			if !ok || loss10 != 200 || jitterMs < 5 || packets < 100 {
				t.Fatalf("before the gap: %d tenths, %d ms, %d packets, ok %v; want 200 tenths and a jitter over 180 packets",
					loss10, jitterMs, packets, ok)
			}

			resume := lastBefore + test.gap
			now = batch(resume, clean)
			window, start, lost, received := downlinkOpenWindow(meter)
			if window != 1 || !start.Equal(now) || lost != 0 || received != 20 {
				t.Fatalf("the feedback that ends the gap: window %d from %v with %d lost, %d received; want window 1 from %v with 0 and 20",
					window, start.Sub(meter.start), lost, received, resume)
			}
			loss10, _, packets, ok = meter.quality(now)
			if test.published {
				if !ok || loss10 != 200 || packets != 180 {
					t.Fatalf("after %v without feedback: %d tenths over %d packets, ok %v; want the closed window's 200 over 180",
						test.gap, loss10, packets, ok)
				}
				return
			}
			if ok {
				t.Fatalf("after %v without feedback the window from before it is reported: %d tenths over %d packets",
					test.gap, loss10, packets)
			}
			// 300 ms on the new window is published, and holds only what
			// arrived since the gap.
			for step := 1; step <= 3; step++ {
				now = batch(resume+time.Duration(step)*100*time.Millisecond, clean)
			}
			loss10, jitterMs, packets, ok = meter.quality(now)
			if !ok || loss10 != 0 || jitterMs != 0 || packets != 80 {
				t.Fatalf("300 ms after the gap: %d tenths, %d ms, %d packets, ok %v; want 0, 0, 80, true",
					loss10, jitterMs, packets, ok)
			}
		})
	}
}

// With feedback every 100 ms the first feedback a second or more after a
// window opened closes it, publishes its counts and is itself counted in the
// next one.
func TestDownlinkMeterClosesAWindowEverySecondOfSteadyFeedback(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	recorder := twcc.NewRecorder(1)
	type closed struct {
		at              time.Duration
		loss10, packets int
	}
	var got []closed
	var window uint32
	for index := 0; index < 30; index++ {
		at := 125*time.Millisecond + time.Duration(index)*100*time.Millisecond
		// 2 of every 20 packets lost: 10 %.
		downlinkBatch(t, meter, recorder, uint16(index*20), at, func(index int) (time.Duration, bool) {
			return 20 * time.Millisecond, index%10 != 5
		})
		current, start, lost, received := downlinkOpenWindow(meter)
		if current == window {
			continue
		}
		if current != window+1 || !start.Equal(meter.start.Add(at)) || lost != 2 || received != 18 {
			t.Fatalf("at %v: window %d after %d, from %v with %d lost, %d received; want the next one, from this feedback, with 2 and 18",
				at, current, window, start.Sub(meter.start), lost, received)
		}
		window = current
		loss10, _, packets := unpackDownlink(meter.result.Load())
		got = append(got, closed{at, loss10, packets})
	}
	// The first window opened with the meter, 125 ms before its first
	// feedback, so it holds nine feedbacks; the others hold ten.
	want := []closed{
		{1025 * time.Millisecond, 100, 180},
		{2025 * time.Millisecond, 100, 200},
		{3025 * time.Millisecond, 100, 200},
	}
	if len(got) != len(want) {
		t.Fatalf("closed windows %+v, want %+v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("closed windows %+v, want %+v", got, want)
		}
	}
}

// Every forwarding goroutine records its own packets at once while the hub
// reads the result; run with -race.
func TestDownlinkMeterRecordsConcurrently(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	var wait sync.WaitGroup
	for writer := 0; writer < 8; writer++ {
		wait.Add(1)
		go func(writer int) {
			defer wait.Done()
			for index := 0; index < 1000; index++ {
				sequence := uint16(writer*1000 + index)
				meter.recordSent(sequence, time.Now())
				if _, ok := meter.sentAt(sequence); !ok {
					t.Errorf("sequence %d not recorded", sequence)
					return
				}
			}
		}(writer)
	}
	wait.Add(1)
	go func() {
		defer wait.Done()
		for index := 0; index < 1000; index++ {
			meter.quality(time.Now())
		}
	}()
	wait.Wait()
}

// The last complete window goes with the open one: it is older still. Left
// in place, it was the figure reported until the new window had its own.
func TestDownlinkMeterDropsTheClosedWindowFromBeforeAFeedbackGap(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	recorder := twcc.NewRecorder(1)
	lossy := func(index int) (time.Duration, bool) {
		return 20*time.Millisecond + time.Duration(index%2)*10*time.Millisecond, index%5 != 2
	}
	clean := func(int) (time.Duration, bool) { return 20 * time.Millisecond, true }
	first := uint16(0)
	// Feedback until 1325 ms: one window has closed, at 20 % loss.
	const lastBefore = 1325 * time.Millisecond
	var now time.Time
	for at := 125 * time.Millisecond; at <= lastBefore; at += 100 * time.Millisecond {
		now = downlinkBatch(t, meter, recorder, first, at, lossy)
		first += 20
	}
	if loss10, _, _, ok := meter.quality(now); !ok || loss10 != 200 {
		t.Fatalf("before the gap: %d tenths, ok %v; want the closed window's 200", loss10, ok)
	}
	now = downlinkBatch(t, meter, recorder, first, lastBefore+10*time.Second, clean)
	if loss10, _, packets, ok := meter.quality(now); ok {
		t.Fatalf("after ten seconds without feedback the window closed before them is reported: %d tenths over %d packets",
			loss10, packets)
	}
}

// downlinkWholeRange is a transport-cc feedback as it comes off the wire: 40
// bytes whose nine run-length chunks report 65535 packets from sequence
// number 0 missing.
func downlinkWholeRange(t *testing.T) *rtcp.TransportLayerCC {
	t.Helper()
	claim := rtcp.TransportLayerCC{
		Header:            rtcp.Header{Padding: true, Count: rtcp.FormatTCC, Type: rtcp.TypeTransportSpecificFeedback, Length: 9},
		PacketStatusCount: 65535,
	}
	for len(claim.PacketChunks) < 9 {
		claim.PacketChunks = append(claim.PacketChunks,
			&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: 8191})
	}
	wire, err := claim.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) != 40 {
		t.Fatalf("the feedback is %d bytes on the wire, want 40", len(wire))
	}
	packets, err := rtcp.Unmarshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	feedback, ok := packets[0].(*rtcp.TransportLayerCC)
	if !ok || feedback.PacketStatusCount != 65535 || len(feedback.PacketChunks) != 9 {
		t.Fatalf("parsed %+v, want a transport-cc feedback of 65535 statuses in 9 chunks", packets[0])
	}
	return feedback
}

// downlinkLastStatuses rebuilds the last count statuses of feedback as a
// feedback of their own, one chunk a status: what an honest receiver reports
// when those packets are all it has to report. The deltas ahead of them move
// into the reference time, so they must add up to whole 64 ms steps.
func downlinkLastStatuses(t *testing.T, feedback *rtcp.TransportLayerCC, count int) *rtcp.TransportLayerCC {
	t.Helper()
	type status struct {
		symbol uint16
		delta  *rtcp.RecvDelta
	}
	var statuses []status
	deltas := feedback.RecvDeltas
	add := func(symbol uint16) {
		if len(statuses) == int(feedback.PacketStatusCount) {
			return
		}
		entry := status{symbol: symbol}
		if symbol == rtcp.TypeTCCPacketReceivedSmallDelta || symbol == rtcp.TypeTCCPacketReceivedLargeDelta {
			entry.delta, deltas = deltas[0], deltas[1:]
		}
		statuses = append(statuses, entry)
	}
	for _, chunk := range feedback.PacketChunks {
		switch chunk := chunk.(type) {
		case *rtcp.RunLengthChunk:
			for index := uint16(0); index < chunk.RunLength; index++ {
				add(chunk.PacketStatusSymbol)
			}
		case *rtcp.StatusVectorChunk:
			for _, symbol := range chunk.SymbolList {
				if chunk.SymbolSize == rtcp.TypeTCCSymbolSizeOneBit && symbol == 1 {
					symbol = rtcp.TypeTCCPacketReceivedSmallDelta
				}
				add(symbol)
			}
		}
	}
	if len(statuses) != int(feedback.PacketStatusCount) || count > len(statuses) {
		t.Fatalf("the chunks hold %d statuses of the %d claimed, and %d are wanted", len(statuses), feedback.PacketStatusCount, count)
	}
	before := len(statuses) - count
	var elapsedUs int64
	for _, entry := range statuses[:before] {
		if entry.delta != nil {
			elapsedUs += entry.delta.Delta
		}
	}
	if elapsedUs%64_000 != 0 {
		t.Fatalf("the deltas ahead of the last %d statuses add up to %d us, not whole 64 ms steps", count, elapsedUs)
	}
	last := &rtcp.TransportLayerCC{
		BaseSequenceNumber: feedback.BaseSequenceNumber + uint16(before),
		PacketStatusCount:  uint16(count),
		ReferenceTime:      feedback.ReferenceTime + uint32(elapsedUs/64_000),
		FbPktCount:         feedback.FbPktCount,
	}
	for _, entry := range statuses[before:] {
		last.PacketChunks = append(last.PacketChunks, &rtcp.RunLengthChunk{PacketStatusSymbol: entry.symbol, RunLength: 1})
		if entry.delta != nil {
			last.RecvDeltas = append(last.RecvDeltas, entry.delta)
		}
	}
	return last
}

// downlinkAccount is everything feedback leaves in a meter.
type downlinkAccount struct {
	lost, received           int
	jitterStarted            bool
	lastTransitUs            int64
	jitterUs, windowJitterUs float64
	fate                     [downlinkRingSize]uint8
	fateSeq                  [downlinkRingSize]uint16
}

func (account *downlinkAccount) String() string {
	return fmt.Sprintf("%d lost, %d received, last transit %d us, jitter %.1f us (window %.1f us)",
		account.lost, account.received, account.lastTransitUs, account.jitterUs, account.windowJitterUs)
}

func downlinkAccountOf(meter *downlinkMeter) *downlinkAccount {
	meter.mu.Lock()
	defer meter.mu.Unlock()
	return &downlinkAccount{
		lost: meter.windowLost, received: meter.windowReceived,
		jitterStarted: meter.jitterStarted, lastTransitUs: meter.lastTransitUs,
		jitterUs: meter.jitterUs, windowJitterUs: meter.windowJitterUs,
		fate: meter.fate, fateSeq: meter.fateSeq,
	}
}

// The meter knows the last downlinkRingSize packets it sent and a feedback
// reports consecutive ones, so whatever a feedback claims, only its last
// downlinkRingSize statuses can be about a packet the meter still knows. A
// feedback that claims more is accounted as those last statuses alone would
// be: the same packets lost and received, at the same arrival times. That it
// is the last ones matters after an outage, when a browser reports thousands
// missing ahead of the first packet that arrived (see
// TestDownlinkMeterAccountsTheFeedbackThatEndsALongOutage).
func TestDownlinkMeterAccountsALongFeedbackAsItsLastRingOfStatuses(t *testing.T) {
	t.Parallel()
	missing := func(count uint16) rtcp.PacketStatusChunk {
		return &rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: count}
	}
	received := func(count uint16) rtcp.PacketStatusChunk {
		return &rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketReceivedSmallDelta, RunLength: count}
	}
	sixRuns := []rtcp.PacketStatusChunk{missing(8191), missing(8191), missing(8191), missing(8191), missing(8191), missing(8191)}
	deltas := func(micros ...int64) []*rtcp.RecvDelta {
		list := make([]*rtcp.RecvDelta, len(micros))
		for index, delta := range micros {
			list[index] = &rtcp.RecvDelta{Type: rtcp.TypeTCCPacketReceivedSmallDelta, Delta: delta}
		}
		return list
	}
	repeat := func(count int, micros ...int64) []int64 {
		var list []int64
		for len(list) < count {
			list = append(list, micros...)
		}
		return list[:count]
	}
	cases := []struct {
		name     string
		sent     int // sequence numbers 0 to sent-1, a millisecond apart
		feedback *rtcp.TransportLayerCC
		// lost and received are what the last ring of statuses comes to,
		// written out so the comparison cannot pass on two empty meters.
		lost, received int
	}{
		{name: "everything reported missing, the last ring of it still known", sent: 65535,
			feedback: downlinkWholeRange(t), lost: downlinkRingSize},
		// Sequence numbers 8192 and up were never sent: the walk went
		// through all 65535 statuses for the 8192 it knew at the front.
		{name: "everything reported missing, only the first ring of it sent", sent: downlinkRingSize,
			feedback: downlinkWholeRange(t)},
		{name: "one status more than the ring", sent: downlinkRingSize + 1,
			feedback: &rtcp.TransportLayerCC{PacketStatusCount: downlinkRingSize + 1,
				PacketChunks: []rtcp.PacketStatusChunk{missing(8191), missing(2)}},
			lost: downlinkRingSize},
		// 49146 missing; 64 received and a status vector, with deltas, still
		// ahead of the last ring; a run of missing that crosses into it
		// (statuses 49217 to 57407, the last ring starts at 57343); then
		// received by run and by vector, and missing to the end.
		{name: "deltas ahead of the last ring and inside it", sent: 65535,
			feedback: &rtcp.TransportLayerCC{PacketStatusCount: 65535, ReferenceTime: 700,
				PacketChunks: append(append([]rtcp.PacketStatusChunk{}, sixRuns...),
					received(64),
					&rtcp.StatusVectorChunk{SymbolSize: rtcp.TypeTCCSymbolSizeTwoBit, SymbolList: []uint16{
						rtcp.TypeTCCPacketNotReceived, rtcp.TypeTCCPacketReceivedSmallDelta, rtcp.TypeTCCPacketReceivedLargeDelta,
						rtcp.TypeTCCPacketNotReceived, rtcp.TypeTCCPacketReceivedSmallDelta, rtcp.TypeTCCPacketReceivedSmallDelta,
						rtcp.TypeTCCPacketNotReceived}},
					missing(8191),
					received(100),
					&rtcp.StatusVectorChunk{SymbolSize: rtcp.TypeTCCSymbolSizeOneBit,
						SymbolList: []uint16{1, 0, 1, 1, 0, 0, 1, 1, 1, 0, 1, 0, 1, 1}},
					&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketReceivedLargeDelta, RunLength: 50},
					missing(7963)),
				RecvDeltas: deltas(append(append(repeat(64, 1000), 16000, 16000, 16000, 16000),
					repeat(100+9+50, 750, 1250, 1500, 500, 1000)...)...)},
			lost: 65 + 5 + 7963, received: 100 + 9 + 50},
		// A run of 20 received, statuses 57337 to 57356: six of them ahead
		// of the last ring and fourteen in it.
		{name: "a run of received packets across the start of the last ring", sent: 65535,
			feedback: &rtcp.TransportLayerCC{PacketStatusCount: 65535, ReferenceTime: 700,
				PacketChunks: append(append([]rtcp.PacketStatusChunk{}, sixRuns...), missing(8191), received(20), missing(8178)),
				RecvDeltas:   deltas(append(repeat(6, 32000), repeat(14, 750, 1250, 2000)...)...)},
			lost: 8178, received: 14},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			account := func(feedback *rtcp.TransportLayerCC) *downlinkAccount {
				meter := newDownlinkMeter()
				for sequence := 0; sequence < test.sent; sequence++ {
					meter.recordSent(uint16(sequence), meter.start.Add(time.Duration(sequence)*time.Millisecond))
				}
				meter.onFeedback(feedback, meter.start.Add(100*time.Millisecond))
				return downlinkAccountOf(meter)
			}
			want := account(downlinkLastStatuses(t, test.feedback, downlinkRingSize))
			if want.lost != test.lost || want.received != test.received {
				t.Fatalf("the last ring of statuses alone: %v; want %d lost, %d received", want, test.lost, test.received)
			}
			if got := account(test.feedback); *got != *want {
				t.Fatalf("a feedback of %d statuses left %v; its last %d statuses alone leave %v",
					test.feedback.PacketStatusCount, got, downlinkRingSize, want)
			}
		})
	}
}

// A run-length chunk claims 8191 statuses in two bytes, so 40 bytes claim
// 65535, and each of them was a step taken under the meter's lock: eight
// times the work of the longest feedback the meter can use, 35 times over in
// one datagram. Such a feedback must cost no more than one of a ring's worth
// of statuses. Not parallel: it compares running times.
func TestDownlinkMeterWalksNoMoreThanARingOfStatuses(t *testing.T) {
	prepare := func() *downlinkMeter {
		meter := newDownlinkMeter()
		for sequence := 0; sequence < 65535; sequence++ {
			meter.recordSent(uint16(sequence), meter.start.Add(time.Duration(sequence)*time.Millisecond))
		}
		return meter
	}
	whole := downlinkWholeRange(t)
	ring := &rtcp.TransportLayerCC{BaseSequenceNumber: 65535 - downlinkRingSize, PacketStatusCount: downlinkRingSize,
		PacketChunks: []rtcp.PacketStatusChunk{
			&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: 8191},
			&rtcp.RunLengthChunk{PacketStatusSymbol: rtcp.TypeTCCPacketNotReceived, RunLength: 1}}}
	wholeMeter, ringMeter := prepare(), prepare()
	now := wholeMeter.start.Add(100 * time.Millisecond)
	// The fastest of many runs each, taken in turn so a busy machine slows
	// both alike. The count changes every time: a repeated feedback is
	// skipped as a duplicate.
	fastest := func(meter *downlinkMeter, feedback *rtcp.TransportLayerCC, best time.Duration, round int) time.Duration {
		feedback.FbPktCount = uint8(round)
		began := time.Now()
		meter.onFeedback(feedback, now)
		if took := time.Since(began); best == 0 || took < best {
			return took
		}
		return best
	}
	var wholeTook, ringTook time.Duration
	for round := 0; round < 200; round++ {
		wholeTook = fastest(wholeMeter, whole, wholeTook, round)
		ringTook = fastest(ringMeter, ring, ringTook, round)
	}
	wholeAccount, ringAccount := downlinkAccountOf(wholeMeter), downlinkAccountOf(ringMeter)
	if wholeAccount.lost != downlinkRingSize || *wholeAccount != *ringAccount {
		t.Fatalf("65535 statuses left %v, the last %d alone %v; want %d lost in both",
			wholeAccount, downlinkRingSize, ringAccount, downlinkRingSize)
	}
	t.Logf("a 40-byte feedback of 65535 statuses: %v; a feedback of %d statuses: %v (%.1f times)",
		wholeTook, downlinkRingSize, ringTook, float64(wholeTook)/float64(ringTook))
	if wholeTook > 3*ringTook {
		t.Fatalf("a 40-byte feedback claiming 65535 statuses took %v, %.1f times the %v of a feedback of %d statuses; want no more than 3 times",
			wholeTook, float64(wholeTook)/float64(ringTook), ringTook, downlinkRingSize)
	}
}

// After an outage a browser reports every packet it missed, up to 32766 of
// them, ahead of the first one that arrived: one feedback, far longer than
// the ring, and the statuses the meter can use are its last ones. Here 10000
// packets are lost between two bursts of 20. The feedback that ends the
// outage counts the lost packets the ring still holds and the 20 that
// arrived. A walk that stopped after the first ring of statuses would leave
// the 20 arrivals out and count the outage as nothing but loss.
func TestDownlinkMeterAccountsTheFeedbackThatEndsALongOutage(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	recorder := twcc.NewRecorder(1)
	const outage = 10000
	sentAt := func(sequence int) time.Time {
		return meter.start.Add(time.Duration(sequence) * time.Millisecond)
	}
	send := func(first, count int, arrives bool) {
		for sequence := first; sequence < first+count; sequence++ {
			meter.recordSent(uint16(sequence), sentAt(sequence))
			if arrives {
				recorder.Record(2, uint16(sequence), sentAt(sequence).Add(20*time.Millisecond).Sub(meter.start).Microseconds()+1_000_000)
			}
		}
	}
	feed := func(now time.Time) (statuses int) {
		for _, packet := range recorder.BuildFeedbackPacket() {
			feedback := packet.(*rtcp.TransportLayerCC)
			statuses += int(feedback.PacketStatusCount)
			meter.onFeedback(feedback, now)
		}
		return statuses
	}
	send(0, 20, true)
	if statuses := feed(sentAt(50)); statuses != 20 {
		t.Fatalf("the feedback before the outage holds %d statuses, want 20", statuses)
	}
	send(20, outage, false)
	send(20+outage, 20, true)
	// Five more leave before the feedback is back: the ring has moved on
	// from what the feedback reports.
	send(40+outage, 5, false)
	now := sentAt(45 + outage)
	if statuses := feed(now); statuses != outage+20 {
		t.Fatalf("the feedback that ends the outage holds %d statuses, want %d", statuses, outage+20)
	}
	// The ring holds the last 8192 sequence numbers sent, 1853 to 10044:
	// 8167 of the lost ones, the 20 that arrived and the 5 not yet reported.
	const stillKnown = downlinkRingSize - 20 - 5
	window, start, lost, received := downlinkOpenWindow(meter)
	if window != 1 || !start.Equal(now) || lost != stillKnown || received != 20 {
		t.Fatalf("the feedback that ends the outage: window %d from %v with %d lost, %d received; want window 1 from %v with %d and 20",
			window, start.Sub(meter.start), lost, received, now.Sub(meter.start), stillKnown)
	}
	if account := downlinkAccountOf(meter); !account.jitterStarted || account.lastTransitUs != 1_020_000 || account.jitterUs != 0 {
		t.Fatalf("after the outage: %v; want the last transit at the 1.02 s every arrival was given and no jitter", account)
	}
}

// The bound is far above what a feedback holds in a call: a browser sends one
// every 50 to 250 ms, a few hundred statuses at most. One of 400, as pion's
// generator builds it, is counted status for status.
func TestDownlinkMeterAccountsAFeedbackOfAFewHundredStatuses(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	recorder := twcc.NewRecorder(1)
	const first, count = 65300, 400
	for index := 0; index < count; index++ {
		sequence := uint16(first + index)
		sentAt := meter.start.Add(time.Duration(index) * time.Millisecond)
		meter.recordSent(sequence, sentAt)
		// Every eighth packet is lost; neither the first nor the last.
		if index%8 != 3 {
			recorder.Record(2, sequence, sentAt.Add(20*time.Millisecond).Sub(meter.start).Microseconds()+1_000_000)
		}
	}
	packets := recorder.BuildFeedbackPacket()
	if len(packets) != 1 {
		t.Fatalf("the generator built %d feedbacks, want one", len(packets))
	}
	feedback := packets[0].(*rtcp.TransportLayerCC)
	if feedback.PacketStatusCount != count {
		t.Fatalf("the generator built a feedback of %d statuses, want %d", feedback.PacketStatusCount, count)
	}
	meter.onFeedback(feedback, meter.start.Add(500*time.Millisecond))
	account := downlinkAccountOf(meter)
	if account.lost != count/8 || account.received != count-count/8 || account.lastTransitUs != 1_020_000 || account.jitterUs != 0 {
		t.Fatalf("a feedback of %d statuses left %v; want %d lost, %d received, a transit of 1.02 s and no jitter",
			count, account, count/8, count-count/8)
	}
	for index := 0; index < count; index++ {
		sequence := uint16(first + index)
		slot := int(sequence) % downlinkRingSize
		want := uint8(downlinkReceived)
		if index%8 == 3 {
			want = downlinkLost
		}
		if account.fate[slot] != want || account.fateSeq[slot] != sequence {
			t.Fatalf("packet %d of the feedback: fate %d for sequence %d, want %d for %d",
				index, account.fate[slot], account.fateSeq[slot], want, sequence)
		}
	}
}
