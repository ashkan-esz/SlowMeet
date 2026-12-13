package tickgrid

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	short = 20 * time.Millisecond
	long  = 100 * time.Millisecond
)

// noTick fails the test if a tick is waiting on the ticker.
func noTick(t *testing.T, ticker *Ticker, when string) {
	t.Helper()
	select {
	case at := <-ticker.C:
		t.Fatalf("%s: got a tick (%v)", when, at)
	default:
	}
}

func TestTickersOfOnePeriodTickTogetherOnTheGrid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		time.Sleep(7 * time.Millisecond)
		first := grid.newTicker(short)
		defer first.Stop()
		time.Sleep(5 * time.Millisecond)
		second := grid.newTicker(short)
		defer second.Stop()

		for tick := 1; tick <= 3; tick++ {
			a, b := <-first.C, <-second.C
			if !a.Equal(b) {
				t.Fatalf("tick %d: tickers of one period ticked at %v and %v", tick, a, b)
			}
			if got, want := a.Sub(grid.epoch), time.Duration(tick)*short; got != want {
				t.Fatalf("tick %d came %v after the grid's start, want %v", tick, got, want)
			}
		}
	})
}

func TestLongerPeriodTicksWithTheShorterOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		time.Sleep(33 * time.Millisecond)
		slow := grid.newTicker(long)
		defer slow.Stop()
		time.Sleep(4 * time.Millisecond)
		fast := grid.newTicker(short)
		defer fast.Stop()

		var fifth time.Time
		for range 4 { // the ticks at 40, 60, 80 and 100 ms
			fifth = <-fast.C
		}
		if at := <-slow.C; !at.Equal(fifth) {
			t.Fatalf("the 100 ms tick came at %v, the 20 ms tick of the same grid point at %v", at, fifth)
		}
	})
}

func TestStopLeavesNoTickAndNoTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		ticker := grid.newTicker(short)
		time.Sleep(short + time.Millisecond)
		synctest.Wait() // the tick at 20 ms is now on the channel

		ticker.Stop()
		noTick(t, ticker, "after Stop")
		ticker.lane.mu.Lock()
		armed := ticker.lane.armed
		ticker.lane.mu.Unlock()
		if armed {
			t.Fatal("the lane's timer is still set with no ticker left")
		}
		time.Sleep(5 * short)
		synctest.Wait()
		noTick(t, ticker, "while stopped")
		ticker.Stop() // a second Stop does nothing

		ticker.Start()
		ticker.Start() // nor does a second Start
		defer ticker.Stop()
		at := <-ticker.C
		if got, want := at.Sub(grid.epoch), 7*short; got != want {
			t.Fatalf("first tick after Start came at %v, want the next grid point %v", got, want)
		}
	})
}

func TestUnreadTickIsNotQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		ticker := grid.newTicker(short)
		defer ticker.Stop()
		time.Sleep(3*short + time.Millisecond)
		synctest.Wait()

		// Three ticks have passed unread; as with time.Ticker the reader
		// finds one, and the next is the one that follows now.
		if got, want := (<-ticker.C).Sub(grid.epoch), short; got != want {
			t.Fatalf("held tick is from %v, want the first one (%v)", got, want)
		}
		noTick(t, ticker, "after the held tick")
		if got, want := (<-ticker.C).Sub(grid.epoch), 4*short; got != want {
			t.Fatalf("next tick came at %v, want %v", got, want)
		}
	})
}

func TestStoppingOneTickerLeavesTheOthersTicking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		tickers := []*Ticker{grid.newTicker(short), grid.newTicker(short), grid.newTicker(short)}
		defer func() {
			for _, ticker := range tickers {
				ticker.Stop()
			}
		}()
		// Each stop moves the lane's last ticker into the gap; every order
		// has to leave the rest in place.
		tickers[0].Stop()
		a, b := <-tickers[1].C, <-tickers[2].C
		if !a.Equal(b) {
			t.Fatalf("remaining tickers ticked at %v and %v", a, b)
		}
		tickers[2].Stop()
		<-tickers[1].C
		tickers[0].Start()
		a, b = <-tickers[0].C, <-tickers[1].C
		if !a.Equal(b) {
			t.Fatalf("restarted and running tickers ticked at %v and %v", a, b)
		}
		time.Sleep(short + time.Millisecond)
		synctest.Wait()
		noTick(t, tickers[2], "stopped ticker")
	})
}

func TestNextIsTheFirstGridPointAfterNow(t *testing.T) {
	grid := newSet()
	for _, test := range []struct{ now, want time.Duration }{
		{0, short},
		{time.Nanosecond, short},
		{short - time.Nanosecond, short},
		{short, 2 * short},
		{short + time.Nanosecond, 2 * short},
		{7*short + 3*time.Millisecond, 8 * short},
		// Before the grid's start, which the clock never is.
		{-time.Nanosecond, 0},
		{-short, 0},
		{-short - time.Nanosecond, -short},
	} {
		if got := grid.next(grid.epoch.Add(test.now), short).Sub(grid.epoch); got != test.want {
			t.Errorf("next(start%+v) = start%+v, want start%+v", test.now, got, test.want)
		}
	}
}

func TestNextExpiresWithTheTickersOfItsPeriod(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		grid := newSet()
		time.Sleep(41 * time.Millisecond)
		ticker := grid.newTicker(long)
		defer ticker.Stop()
		deadline := grid.next(time.Now(), long)
		if at := <-ticker.C; !at.Equal(deadline) {
			t.Fatalf("ticker ticked at %v, the deadline of the same period is %v", at, deadline)
		}
	})
}

func TestNonPositivePeriodPanics(t *testing.T) {
	for name, call := range map[string]func(){
		"NewTicker": func() { NewTicker(0) },
		"Next":      func() { Next(time.Now(), -time.Second) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic for a non-positive period", name)
				}
			}()
			call()
		}()
	}
}

// The process's grid is shared by every peer: tickers start, stop and are
// read from many goroutines at once. Run with -race.
func TestConcurrentStartStopAndRead(t *testing.T) {
	const period = time.Millisecond
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := NewTicker(period)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					ticker.Stop()
					ticker.Start()
				}
			}
		}()
	}
	time.Sleep(50 * period)
	close(stop)
	wg.Wait()
	grids.mu.Lock()
	lane := grids.lanes[period]
	grids.mu.Unlock()
	lane.mu.Lock()
	defer lane.mu.Unlock()
	if len(lane.tickers) != 0 || lane.armed {
		t.Fatalf("after every ticker stopped: %d tickers left, timer set: %v", len(lane.tickers), lane.armed)
	}
}
