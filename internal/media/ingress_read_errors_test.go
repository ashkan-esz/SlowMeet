package media

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// A publisher packet that does not parse is skipped and counted; the
// publication stays and its read loop goes on reading the packets after it,
// across read-deadline polls on video. The loops used to end the publication
// on the first such packet, and the library does not fire OnTrack again for
// the same SSRC, so the tile stayed frozen until the publisher reconnected.
func TestPublicationSurvivesPacketThatDoesNotParse(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kind      pion.RTPCodecType
		role      SourceRole
		codec     pion.RTPCodecCapability
		readCount func(*Router) uint64
	}{
		{
			name:      "audio",
			kind:      pion.RTPCodecTypeAudio,
			role:      SourceRoleAudio,
			codec:     pion.RTPCodecCapability{MimeType: pion.MimeTypeOpus, ClockRate: 48_000, Channels: 2},
			readCount: func(r *Router) uint64 { return r.AudioDrops().ReadErrors },
		},
		{
			name:      "video",
			kind:      pion.RTPCodecTypeVideo,
			role:      SourceRoleScreen,
			codec:     pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000},
			readCount: func(r *Router) uint64 { return r.VideoDrops().ReadErrors },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parallelPeerTest(t)
			router := NewRouter()
			sourceClient := newIntegrationPeer(t)
			sourceIngress := newIntegrationWrapperPeer(t)
			t.Cleanup(func() {
				router.Unregister("source")
				_ = sourceClient.Close()
				_ = sourceIngress.Close()
			})
			if _, err := sourceIngress.Connection().AddTransceiverFromKind(tc.kind,
				pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
				t.Fatal(err)
			}
			router.Register("source", sourceIngress, nil)
			sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
				router.Publish("source", tc.role, sourceIngress, track)
			})
			source := newIntegrationTrack(tc.codec, "bad-packet-"+tc.name)
			if _, err := sourceClient.AddTrack(source); err != nil {
				t.Fatal(err)
			}
			negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
			waitIntegrationPeerConnected(t, sourceClient, "publisher")
			waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")
			sendIntegrationPacket(t, source, tc.kind, tc.codec.ClockRate, 1)
			waitIntegrationPublicationCount(t, router, 1)
			key := publicationKey("source", tc.role, "")
			pub := router.currentPublication(key)
			if pub == nil {
				t.Fatal("publication was not registered")
			}

			// The padding bit with a zero padding length: the header parses,
			// so SRTP passes the packet on, but rtp.Packet.Unmarshal rejects
			// it. A zero PaddingSize makes the library take the padding from
			// the end of the payload, the way older pion/rtp users wrote it.
			bad := &rtp.Packet{Header: rtp.Header{Version: 2, Padding: true, SequenceNumber: 2,
				Timestamp: 2 * tc.codec.ClockRate / 10}, Payload: []byte{1, 2, 3, 0}}
			if err := source.WriteRTP(bad); err != nil {
				t.Fatalf("write packet that does not parse: %v", err)
			}
			deadline := time.Now().Add(routerIntegrationTimeout)
			for tc.readCount(router) == 0 {
				if time.Now().After(deadline) {
					t.Fatal("the packet that does not parse was never read")
				}
				time.Sleep(5 * time.Millisecond)
			}
			// Longer than the video loop's read poll, so the loop wakes on its
			// deadline at least once after the bad packet.
			time.Sleep(3 * videoRTXReadPollInterval)
			readBefore := pub.lastPacketAt.Load()
			for sequence := uint16(3); sequence < 8; sequence++ {
				sendIntegrationPacket(t, source, tc.kind, tc.codec.ClockRate, sequence)
				time.Sleep(10 * time.Millisecond)
			}
			for pub.lastPacketAt.Load() == readBefore {
				if pub.readStopped.Load() {
					t.Fatal("the publication's read loop stopped at the packet that does not parse")
				}
				if time.Now().After(deadline) {
					t.Fatal("no packet after the one that does not parse was read")
				}
				time.Sleep(5 * time.Millisecond)
			}
			if current := router.currentPublication(key); current != pub {
				t.Fatalf("publication after the packet that does not parse = %p, want the same %p", current, pub)
			}
			if pub.readStopped.Load() {
				t.Fatal("the publication's read loop stopped")
			}
			if got := tc.readCount(router); got != 1 {
				t.Fatalf("counted %d read errors, want the one bad packet", got)
			}
		})
	}
}

// skip ends the publication only when the track is closed, a read deadline
// passed that the loop did not re-arm, or failed reads keep coming; it drops
// a packet that could not be read, and a packet of an unknown payload type
// without counting it.
func TestIngressReadErrorsSkipOnlyPacketErrors(t *testing.T) {
	t.Parallel()
	pub := &publication{sourceID: "p", role: SourceRoleAudio}
	for _, tc := range []struct {
		err       error
		wantSkip  bool
		wantCount int
	}{
		{err: io.EOF},
		{err: fmt.Errorf("srtp: %w", io.EOF)},
		{err: io.ErrClosedPipe},
		{err: &net.OpError{Op: "read", Net: "udp", Err: net.ErrClosed}},
		{err: os.ErrDeadlineExceeded},
		{err: pion.ErrCodecNotFound, wantSkip: true},
		{err: fmt.Errorf("track: %w", pion.ErrCodecNotFound), wantSkip: true},
		{err: errors.New("packet too short to parse"), wantSkip: true, wantCount: 1},
	} {
		var readErrors ingressReadErrors
		counted := 0
		if got := readErrors.skip(pub, tc.err, func() { counted++ }); got != tc.wantSkip || counted != tc.wantCount {
			t.Errorf("skip(%v) = %t counting %d, want %t counting %d", tc.err, got, counted, tc.wantSkip, tc.wantCount)
		}
	}
}

// A read error that comes back on every read ends the publication after the
// cap instead of spinning for its life; a packet read in between restarts the
// count, as the loops do.
func TestIngressReadErrorsCapConsecutiveFailures(t *testing.T) {
	t.Parallel()
	pub := &publication{sourceID: "p", role: SourceRoleScreen}
	failure := errors.New("persistent failure")
	var readErrors ingressReadErrors
	counted := 0
	count := func() { counted++ }
	for range ingressMaxConsecutiveReadErrors - 1 {
		if !readErrors.skip(pub, failure, count) {
			t.Fatalf("stopped after %d failures, before the cap", counted)
		}
	}
	readErrors.consecutive = 0
	for range ingressMaxConsecutiveReadErrors - 1 {
		if !readErrors.skip(pub, failure, count) {
			t.Fatal("a packet read in between did not restart the count")
		}
	}
	if readErrors.skip(pub, failure, count) {
		t.Fatalf("still skipping after %d failures in a row", ingressMaxConsecutiveReadErrors)
	}
	if want := 2*(ingressMaxConsecutiveReadErrors-1) + 1; counted != want {
		t.Fatalf("counted %d read errors, want %d", counted, want)
	}
}
