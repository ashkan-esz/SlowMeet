// Package tickgrid hands out tickers whose ticks fall on one process-wide
// grid, so that periodic work of the same period, or of a multiple of it,
// wakes the process once instead of once for each ticker.
//
// A media server is idle between packets, and on a small virtual machine a
// wake from idle costs far more than the work done in it
// (docs/vps-cpu-investigation-measurements.md). The Go runtime also waits for
// timers in whole milliseconds: a timer that finds the process idle wakes it
// once up to a millisecond early and again when it is due. Every participant
// has timers of its own (congestion feedback every 100 ms, for one), each
// started when that participant joined, so five participants' timers were
// five times the wakes of one. A grid ticker of period p ticks at the
// multiples of p counted from the process's start, whenever it was created:
// all tickers of one period tick in the same wake, and so do those of 20 ms
// and 100 ms at every fifth tick of the former.
//
// A grid ticker keeps what time.Ticker gives its reader: one tick a period,
// the time of the tick on the channel, and a tick dropped rather than queued
// when the reader has not taken the one before. What differs is the phase,
// which a time.Ticker takes from the moment it is created and a grid ticker
// from the grid, so its first tick comes after anything up to one period
// instead of exactly one.
package tickgrid

import (
	"sync"
	"time"
)

// grids is the process's grid: every ticker made with NewTicker is on it.
var grids = newSet()

// NewTicker returns a running ticker of the given period on the process's
// grid. Stop it when it is no longer read; a stopped ticker costs nothing.
// The period must be positive.
func NewTicker(period time.Duration) *Ticker {
	return grids.newTicker(period)
}

// Next returns the first point of the process's grid of the given period
// after now. A deadline set to it expires together with the grid's tickers
// of that period.
func Next(now time.Time, period time.Duration) time.Time {
	return grids.next(now, period)
}

// Ticker delivers the grid's ticks of one period on C.
type Ticker struct {
	// C receives the time of each tick. It holds one tick: a tick that finds
	// the previous one unread is dropped.
	C <-chan time.Time

	c     chan time.Time
	lane  *lane
	index int // position in lane.tickers, or -1 while stopped; guarded by lane.mu
}

// Ch returns C, for readers that take a ticker as an interface.
func (t *Ticker) Ch() <-chan time.Time {
	return t.C
}

// Stop ends the ticks until Start. No tick sent before Stop is left on C.
// Stopping a stopped ticker does nothing.
func (t *Ticker) Stop() {
	t.lane.remove(t)
}

// Start resumes a stopped ticker at the grid's next tick. Starting a running
// ticker does nothing.
func (t *Ticker) Start() {
	t.lane.add(t)
}

// set is a grid: a start time and one lane for each period in use. The
// process has one; tests make their own.
type set struct {
	epoch time.Time

	mu    sync.Mutex
	lanes map[time.Duration]*lane
}

func newSet() *set {
	return &set{epoch: time.Now(), lanes: make(map[time.Duration]*lane)}
}

func (s *set) next(now time.Time, period time.Duration) time.Time {
	if period <= 0 {
		panic("tickgrid: non-positive period")
	}
	elapsed := now.Sub(s.epoch)
	n := elapsed / period
	if elapsed%period < 0 {
		// Go's division rounds toward zero; a time before the start (never
		// the clock's own) still gets the first point after it.
		n--
	}
	return s.epoch.Add((n + 1) * period)
}

func (s *set) newTicker(period time.Duration) *Ticker {
	if period <= 0 {
		panic("tickgrid: non-positive period")
	}
	s.mu.Lock()
	l := s.lanes[period]
	if l == nil {
		// A lane is kept once made: the periods are a handful of constants,
		// and a lane without tickers holds no running timer.
		l = &lane{set: s, period: period}
		s.lanes[period] = l
	}
	s.mu.Unlock()
	c := make(chan time.Time, 1)
	t := &Ticker{C: c, c: c, lane: l, index: -1}
	l.add(t)
	return t
}

// lane is the tickers of one period and the one timer that serves them.
type lane struct {
	set    *set
	period time.Duration

	mu      sync.Mutex
	tickers []*Ticker
	timer   *time.Timer
	armed   bool
}

func (l *lane) add(t *Ticker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t.index >= 0 {
		return
	}
	t.index = len(l.tickers)
	l.tickers = append(l.tickers, t)
	if !l.armed {
		l.arm(time.Now())
	}
}

func (l *lane) remove(t *Ticker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t.index < 0 {
		return
	}
	last := len(l.tickers) - 1
	moved := l.tickers[last]
	l.tickers[t.index] = moved
	moved.index = t.index
	l.tickers[last] = nil
	l.tickers = l.tickers[:last]
	t.index = -1
	// Ticks are sent under the lock, so none can follow this one.
	select {
	case <-t.c:
	default:
	}
	if len(l.tickers) == 0 && l.armed {
		// Nobody to tick for: the process must not wake for an empty lane.
		l.timer.Stop()
		l.armed = false
	}
}

// arm sets the timer to the first grid point after now. The caller holds mu.
func (l *lane) arm(now time.Time) {
	wait := l.set.next(now, l.period).Sub(now)
	if l.timer == nil {
		l.timer = time.AfterFunc(wait, l.tick)
	} else {
		l.timer.Reset(wait)
	}
	l.armed = true
}

func (l *lane) tick() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.tickers) == 0 {
		// The last ticker stopped while this tick was on its way, and remove
		// has already let the timer go.
		return
	}
	now := time.Now()
	for _, t := range l.tickers {
		select {
		case t.c <- now:
		default:
		}
	}
	l.arm(now)
}
