package webrtc

import (
	"testing"
	"time"
)

// The queueing delay is the window's smallest transit above the smallest of
// the last ten seconds: what a queue that never empties adds, and not what
// a lossy radio link or a burst the queue absorbs shows.
func TestDownlinkMeterMeasuresQueueingDelay(t *testing.T) {
	t.Parallel()
	const spacing = 5 * time.Millisecond
	// perSecond is how many packets downlinkRun sends in a second.
	const perSecond = int(time.Second / spacing)
	cases := []struct {
		name               string
		count              int
		arrive             func(int) (time.Duration, bool)
		minQueue, maxQueue int
	}{
		{name: "clean link", count: 4 * perSecond, arrive: func(int) (time.Duration, bool) {
			return 40 * time.Millisecond, true
		}, maxQueue: 2},
		{name: "12 percent random loss without a queue", count: 6 * perSecond, arrive: func(index int) (time.Duration, bool) {
			// 3 of every 25 packets, spread out, and 30 ms of radio jitter.
			return 40*time.Millisecond + time.Duration(index%7)*5*time.Millisecond,
				index%25 != 3 && index%25 != 11 && index%25 != 19
		}, maxQueue: 2},
		{name: "bursts the queue drains within a window", count: 6 * perSecond, arrive: func(index int) (time.Duration, bool) {
			// Every 200 ms a keyframe-sized burst waits up to 300 ms, then
			// the queue empties.
			if phase := index % 40; phase < 10 {
				return 40*time.Millisecond + time.Duration(10-phase)*30*time.Millisecond, true
			}
			return 40 * time.Millisecond, true
		}, maxQueue: 2},
		{name: "a queue that builds and stands", count: 6 * perSecond, arrive: func(index int) (time.Duration, bool) {
			// 2 s clean, then the queue grows 2 ms a packet (more is sent
			// than the link carries) to 500 ms and stays there.
			if index < 2*perSecond {
				return 40 * time.Millisecond, true
			}
			return 40*time.Millisecond + min(time.Duration(index-2*perSecond)*2*time.Millisecond, 500*time.Millisecond), true
		}, minQueue: 480, maxQueue: 510},
		{name: "a standing queue with loss", count: 6 * perSecond, arrive: func(index int) (time.Duration, bool) {
			if index < 2*perSecond {
				return 40 * time.Millisecond, true
			}
			return 40*time.Millisecond + min(time.Duration(index-2*perSecond)*time.Millisecond, 350*time.Millisecond), index%10 != 0
		}, minQueue: 330, maxQueue: 360},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			meter := newDownlinkMeter()
			now := downlinkRun(t, meter, 0, test.count, test.arrive)
			queueMs, ok := meter.queueDelay(now)
			if !ok {
				t.Fatal("no queueing delay after seconds of feedback")
			}
			if queueMs < test.minQueue || queueMs > test.maxQueue {
				t.Fatalf("queueing delay %d ms, want %d-%d", queueMs, test.minQueue, test.maxQueue)
			}
			if _, ok := meter.queueDelay(now.Add(3 * time.Second)); ok {
				t.Fatal("a queueing delay without feedback for 3 s is still reported")
			}
		})
	}
}

// A longer path (a handover to another cell) reads as queueing only until
// the baseline's span has passed; then it is the new empty-queue transit.
func TestDownlinkMeterQueueBaselineFollowsALongerPath(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	const perSecond = 200
	delay := func(index int) (time.Duration, bool) {
		if index < 3*perSecond {
			return 40 * time.Millisecond, true
		}
		return 240 * time.Millisecond, true
	}
	now := downlinkRun(t, meter, 0, 5*perSecond, delay)
	if queueMs, ok := meter.queueDelay(now); !ok || queueMs < 190 || queueMs > 210 {
		t.Fatalf("2 s after the path grew by 200 ms: queueing delay %d ms (ok %v), want about 200", queueMs, ok)
	}

	meter = newDownlinkMeter()
	now = downlinkRun(t, meter, 0, 16*perSecond, delay)
	if queueMs, ok := meter.queueDelay(now); !ok || queueMs > 2 {
		t.Fatalf("13 s after the path grew by 200 ms: queueing delay %d ms (ok %v), want 0", queueMs, ok)
	}
}

// A queue that drains reads as drained within about a window: the delay
// comes from the newest windows, not the worst of the baseline's span.
func TestDownlinkMeterQueueingDelayEasesWhenTheQueueDrains(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	const perSecond = 200
	now := downlinkRun(t, meter, 0, 8*perSecond, func(index int) (time.Duration, bool) {
		switch {
		case index < 2*perSecond:
			return 40 * time.Millisecond, true
		case index < 5*perSecond:
			return 40*time.Millisecond + min(time.Duration(index-2*perSecond)*2*time.Millisecond, 400*time.Millisecond), true
		default:
			// Drains 4 ms a packet (faster than it is sent: 5 ms) to empty.
			return 40*time.Millisecond + max(400*time.Millisecond-time.Duration(index-5*perSecond)*4*time.Millisecond, 0), true
		}
	})
	if queueMs, ok := meter.queueDelay(now); !ok || queueMs > 2 {
		t.Fatalf("2.5 s after the queue drained: queueing delay %d ms (ok %v), want 0", queueMs, ok)
	}
}

// A jump in the participant's clock that no queue explains (its 24-bit
// reference time wrapped) starts the baseline over instead of reading as a
// queue of hours or a negative one.
func TestDownlinkMeterQueueBaselineRestartsOnAClockJump(t *testing.T) {
	t.Parallel()
	meter := newDownlinkMeter()
	const perSecond = 200
	now := downlinkRun(t, meter, 0, 4*perSecond, func(index int) (time.Duration, bool) {
		if index < 2*perSecond {
			return 40 * time.Millisecond, true
		}
		return time.Hour + 40*time.Millisecond, true
	})
	if queueMs, ok := meter.queueDelay(now); !ok || queueMs > 2 {
		t.Fatalf("after a clock jump of an hour: queueing delay %d ms (ok %v), want 0", queueMs, ok)
	}
}

func TestPackDownlinkQueueRoundTrips(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		packets         int
		queueUs         int64
		wantMs, wantPkt int
	}{
		{packets: 20, queueUs: 0, wantMs: 0, wantPkt: 20},
		{packets: 1, queueUs: 499, wantMs: 0, wantPkt: 1},
		{packets: 1, queueUs: 500, wantMs: 1, wantPkt: 1},
		{packets: 300, queueUs: 2_345_600, wantMs: 2346, wantPkt: 300},
		{packets: 5, queueUs: -7_000, wantMs: 0, wantPkt: 5},
		{packets: 1 << 40, queueUs: 1 << 50, wantMs: 1<<32 - 1, wantPkt: 1<<31 - 1},
	} {
		value := packDownlinkQueue(test.packets, test.queueUs)
		if value == 0 {
			t.Fatalf("packDownlinkQueue(%d, %d) = 0", test.packets, test.queueUs)
		}
		if queueMs, packets := unpackDownlinkQueue(value); queueMs != test.wantMs || packets != test.wantPkt {
			t.Fatalf("packDownlinkQueue(%d, %d) unpacks to %d ms, %d packets; want %d, %d",
				test.packets, test.queueUs, queueMs, packets, test.wantMs, test.wantPkt)
		}
	}
	if packDownlinkQueue(0, 1000) != 0 {
		t.Fatal("a window without packets packs to a value")
	}
}
