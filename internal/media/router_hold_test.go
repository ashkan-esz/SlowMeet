package media

import (
	"errors"
	"testing"
	"time"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/webrtc"
)

// After a publication swap a receiver keeps its sender and SSRC, so the
// resumed publisher's audio must continue that receiver's sequence numbers
// and timestamps instead of jumping to the new source's own (B11).
func TestAudioRebaseContinuesSwappedStream(t *testing.T) {
	t.Parallel()
	predecessor := &publicationTarget{}
	predecessor.lastAudio.Store(uint64(65534)<<32 | uint64(4_000_000_000))
	predecessor.hasLastAudio.Store(true)
	rebase := &audioRebase{predecessor: predecessor}

	shared := &rtp.Packet{Header: rtp.Header{SequenceNumber: 1200, Timestamp: 77}}
	first := rebase.apply(shared)
	if first.SequenceNumber != 65535 || first.Timestamp != 4_000_000_000+audioRebaseFrameTicks {
		t.Fatalf("first packet after the swap = seq %d ts %d, want seq 65535 ts %d",
			first.SequenceNumber, first.Timestamp, uint32(4_000_000_000+audioRebaseFrameTicks))
	}
	if shared.SequenceNumber != 1200 || shared.Timestamp != 77 {
		t.Fatal("the packet shared with other receivers was modified")
	}
	second := rebase.apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 1201, Timestamp: 77 + 960}})
	if second.SequenceNumber != 0 || second.Timestamp != 4_000_000_000+2*audioRebaseFrameTicks {
		t.Fatalf("second packet = seq %d ts %d, want the stream to continue across the wrap", second.SequenceNumber, second.Timestamp)
	}

	// A predecessor that never wrote audio leaves the new source untouched.
	untouched := (&audioRebase{predecessor: &publicationTarget{}}).apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 9, Timestamp: 10}})
	if untouched.SequenceNumber != 9 || untouched.Timestamp != 10 {
		t.Fatalf("packet without a predecessor stream = seq %d ts %d, want unchanged", untouched.SequenceNumber, untouched.Timestamp)
	}

	// The timestamp step follows the wall-clock gap at the Opus clock: after
	// 2 s of silence the stream advances about 96000 ticks, and sequence
	// numbers still continue by one.
	gapped := &publicationTarget{}
	gapped.lastAudio.Store(uint64(7)<<32 | uint64(1000))
	gapped.hasLastAudio.Store(true)
	gapped.lastAudioAt.Store(time.Now().Add(-2 * time.Second).UnixNano())
	stretched := (&audioRebase{predecessor: gapped, clockRate: 48000}).apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 500, Timestamp: 42}})
	if stretched.SequenceNumber != 8 {
		t.Fatalf("sequence after a 2 s gap = %d, want 8 (continues by one)", stretched.SequenceNumber)
	}
	if advance := stretched.Timestamp - 1000; advance < 96000 || advance > 96000+4800 {
		t.Fatalf("timestamp advance after a 2 s gap = %d, want about 96000", advance)
	}

	// A short gap keeps the 20 ms step.
	brief := &publicationTarget{}
	brief.lastAudio.Store(uint64(7)<<32 | uint64(1000))
	brief.hasLastAudio.Store(true)
	brief.lastAudioAt.Store(time.Now().Add(-5 * time.Millisecond).UnixNano())
	briefPacket := (&audioRebase{predecessor: brief, clockRate: 48000}).apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 500, Timestamp: 42}})
	if advance := briefPacket.Timestamp - 1000; advance != audioRebaseFrameTicks {
		t.Fatalf("timestamp advance after a 5 ms gap = %d, want %d", advance, audioRebaseFrameTicks)
	}
}

// gapTicks sizes the timestamp step across a swap: never less than one 20 ms
// Opus frame, otherwise the wall-clock gap at the codec clock rate.
func TestAudioRebaseGapTicks(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0)
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	// 2^32+101 ticks at 48 kHz is 1431655799 * 62500 ns exactly, so the gap
	// is the whole wrapped value before truncation.
	const wrapElapsed = time.Duration(1431655799) * 62500
	tests := []struct {
		name      string
		clockRate uint32
		lastAt    int64
		want      uint32
	}{
		{name: "no last packet time", clockRate: 48000, lastAt: 0, want: audioRebaseFrameTicks},
		{name: "last packet at now", clockRate: 48000, lastAt: now.UnixNano(), want: audioRebaseFrameTicks},
		{name: "last packet in the future", clockRate: 48000, lastAt: now.Add(time.Second).UnixNano(), want: audioRebaseFrameTicks},
		{name: "zero clock rate falls back to 48 kHz", clockRate: 0, lastAt: ago(time.Second), want: 48000},
		{name: "5 ms gap keeps the 20 ms floor", clockRate: 48000, lastAt: ago(5 * time.Millisecond), want: audioRebaseFrameTicks},
		{name: "gap of exactly the floor", clockRate: 48000, lastAt: ago(20 * time.Millisecond), want: audioRebaseFrameTicks},
		{name: "1 s gap at 48 kHz", clockRate: 48000, lastAt: ago(time.Second), want: 48000},
		{name: "1 s gap at 16 kHz", clockRate: 16000, lastAt: ago(time.Second), want: 16000},
		{name: "1 h gap at 48 kHz does not truncate", clockRate: 48000, lastAt: ago(time.Hour), want: 3600 * 48000},
		// Current behaviour, asserted as it is: the floor check runs on the
		// untruncated uint64 gap, so a gap of 2^32+101 ticks (about 24.9 h)
		// returns uint32(2^32+101) = 101, below audioRebaseFrameTicks, even
		// though the gapTicks doc says the step is never less than that.
		{name: "gap of 2^32+101 ticks wraps below the floor", clockRate: 48000, lastAt: ago(wrapElapsed), want: 101},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rebase := &audioRebase{clockRate: tt.clockRate}
			if got := rebase.gapTicks(tt.lastAt, now); got != tt.want {
				t.Fatalf("gapTicks = %d, want %d", got, tt.want)
			}
		})
	}
}

// A publication whose media ends is kept while its publisher is in the
// reconnect grace window and after it resumed onto a new peer, so the resume
// swaps into the same receiver senders (B9); it is removed when the media
// ended on the publisher's current peer, or once the publisher is gone.
func TestKeepStoppedPublicationAcrossResume(t *testing.T) {
	t.Parallel()
	router := NewRouter()
	oldPeer, newPeer := &webrtc.Peer{}, &webrtc.Peer{}
	pub := &publication{key: "p|camera", sourceID: "p", role: SourceRoleCamera, source: oldPeer}
	keep := func() bool {
		router.mu.RLock()
		defer router.mu.RUnlock()
		return router.keepStoppedPublicationLocked(pub)
	}

	router.Register("p", oldPeer, nil)
	if keep() {
		t.Fatal("media that ended on the publisher's current peer must be removed")
	}

	router.HoldPublications("p")
	if !keep() {
		t.Fatal("a publication must be kept while its publisher is in the grace window")
	}

	router.Register("p", newPeer, nil)
	router.mu.RLock()
	_, stillHeld := router.heldSources["p"]
	router.mu.RUnlock()
	if stillHeld {
		t.Fatal("registering the resumed peer must release the grace hold")
	}
	if !keep() {
		t.Fatal("the predecessor peer's publication must be kept for the resume to swap into")
	}
	resumed := &publication{key: "p|camera", sourceID: "p", role: SourceRoleCamera, source: newPeer}
	router.mu.RLock()
	keepResumed := router.keepStoppedPublicationLocked(resumed)
	router.mu.RUnlock()
	if keepResumed {
		t.Fatal("media that ended on the resumed peer itself must be removed")
	}

	router.HoldPublications("p")
	router.Unregister("p")
	if keep() {
		t.Fatal("an unregistered publisher's publications must not be kept")
	}
}

// A publication kept for a resume is removed when the resumed publisher does
// not re-publish its key within the kept-publication timeout, whether its
// media ended during the grace window or after the resume; a re-published key
// replaces it and is left alone.
func TestKeptPublicationExpiresWithoutRepublish(t *testing.T) {
	t.Parallel()
	const timeout = 30 * time.Millisecond
	registered := func(router *Router, pub *publication) bool {
		router.mu.RLock()
		defer router.mu.RUnlock()
		return router.pubs[pub.key] == pub
	}
	newKept := func(router *Router, key string, source *webrtc.Peer) *publication {
		pub := &publication{key: key, sourceID: "p", role: SourceRoleCamera, source: source,
			tracks: map[string]*publicationTarget{}, senders: map[string]*pion.RTPSender{}}
		router.mu.Lock()
		router.pubs[key] = pub
		router.mu.Unlock()
		return pub
	}
	stopped := errors.New("peer closed")

	t.Run("media ended during the grace window", func(t *testing.T) {
		t.Parallel()
		router := NewRouter()
		router.keptPublicationTimeout = timeout
		oldPeer, newPeer := &webrtc.Peer{}, &webrtc.Peer{}
		router.Register("p", oldPeer, nil)
		pub := newKept(router, "p/camera", oldPeer)
		router.HoldPublications("p")
		router.reportPublicationReadStop(pub, stopped)
		time.Sleep(3 * timeout)
		if !registered(router, pub) {
			t.Fatal("a held publication expired before the publisher resumed")
		}
		router.Register("p", newPeer, nil)
		waitKeptPublicationRemoved(t, func() bool { return !registered(router, pub) })
	})

	t.Run("media ended after the resume", func(t *testing.T) {
		t.Parallel()
		router := NewRouter()
		router.keptPublicationTimeout = timeout
		oldPeer, newPeer := &webrtc.Peer{}, &webrtc.Peer{}
		router.Register("p", oldPeer, nil)
		pub := newKept(router, "p/camera", oldPeer)
		router.HoldPublications("p")
		router.Register("p", newPeer, nil)
		router.reportPublicationReadStop(pub, stopped)
		if !registered(router, pub) {
			t.Fatal("the predecessor's publication must be kept for the resume to swap into")
		}
		waitKeptPublicationRemoved(t, func() bool { return !registered(router, pub) })
	})

	t.Run("re-published key is not removed", func(t *testing.T) {
		t.Parallel()
		router := NewRouter()
		router.keptPublicationTimeout = timeout
		oldPeer, newPeer := &webrtc.Peer{}, &webrtc.Peer{}
		router.Register("p", oldPeer, nil)
		pub := newKept(router, "p/camera", oldPeer)
		router.HoldPublications("p")
		router.reportPublicationReadStop(pub, stopped)
		router.Register("p", newPeer, nil)
		republished := newKept(router, "p/camera", newPeer)
		time.Sleep(4 * timeout)
		if !registered(router, republished) {
			t.Fatal("the expiry of the kept publication removed the re-published one")
		}
	})
}

func waitKeptPublicationRemoved(t *testing.T, removed func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !removed() {
		if time.Now().After(deadline) {
			t.Fatal("kept publication was not removed after a resume without re-publish")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
