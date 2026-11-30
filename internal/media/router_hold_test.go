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
