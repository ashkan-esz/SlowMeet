package signaling

import (
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	pion "github.com/pion/webrtc/v4"
)

// dtlsTestBrowser is a pion peer connection joined to the hub over a real
// WebSocket, standing in for a browser. A goroutine reads every signaling
// message, answers the hub's offers and adds its candidates; closed is
// closed when the hub ends the WebSocket.
type dtlsTestBrowser struct {
	conn    *websocket.Conn
	peer    *pion.PeerConnection
	writeMu sync.Mutex
	closed  chan struct{}
}

func (b *dtlsTestBrowser) send(msg Message) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.conn.WriteJSON(msg)
}

// joinDTLSTestBrowser joins the hub and sends the browser's offer (with its
// candidates in it), after offerSDP rewrites it when set.
func joinDTLSTestBrowser(t *testing.T, socketURL string, offerSDP func(string) string) *dtlsTestBrowser {
	t.Helper()
	p, response, err := dialAndJoin(socketURL, "Avery", "")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	t.Cleanup(func() { _ = p.conn.Close() })
	if response.Type != TypeParticipant {
		t.Fatalf("join response = %+v", response)
	}
	_ = p.conn.SetReadDeadline(time.Time{})
	peer, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	b := &dtlsTestBrowser{conn: p.conn, peer: peer, closed: make(chan struct{})}
	go func() {
		defer close(b.closed)
		for {
			var msg Message
			if err := b.conn.ReadJSON(&msg); err != nil {
				return
			}
			switch msg.Type {
			case TypeAnswer:
				_ = peer.SetRemoteDescription(pion.SessionDescription{Type: pion.SDPTypeAnswer, SDP: msg.SDP})
			case TypeCandidate:
				_ = peer.AddICECandidate(pion.ICECandidateInit{
					Candidate: msg.Candidate, SDPMid: msg.SDPMid, SDPMLineIndex: msg.SDPMLineIndex,
				})
			case TypeOffer:
				if peer.SetRemoteDescription(pion.SessionDescription{Type: pion.SDPTypeOffer, SDP: msg.SDP}) != nil {
					continue
				}
				answer, err := peer.CreateAnswer(nil)
				if err != nil || peer.SetLocalDescription(answer) != nil {
					continue
				}
				_ = b.send(Message{Version: ProtocolVersion, Type: TypeAnswer, SDP: answer.SDP})
			}
		}
	}()
	if _, err := peer.AddTransceiverFromKind(pion.RTPCodecTypeAudio,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionSendrecv}); err != nil {
		t.Fatalf("add browser transceiver: %v", err)
	}
	offer, err := peer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create browser offer: %v", err)
	}
	gathered := pion.GatheringCompletePromise(peer)
	if err := peer.SetLocalDescription(offer); err != nil {
		t.Fatalf("set browser offer: %v", err)
	}
	<-gathered
	sdp := peer.LocalDescription().SDP
	if offerSDP != nil {
		sdp = offerSDP(sdp)
	}
	if err := b.send(Message{Version: ProtocolVersion, Type: TypeOffer, SDP: sdp}); err != nil {
		t.Fatalf("send browser offer: %v", err)
	}
	return b
}

// awaitSignalingClosed fails the test unless the hub closes the browser's
// WebSocket within the deadline.
func (b *dtlsTestBrowser) awaitSignalingClosed(t *testing.T, within time.Duration, why string) {
	t.Helper()
	select {
	case <-b.closed:
	case <-time.After(within):
		t.Fatalf("signaling connection stayed open %s after %s", within, why)
	}
}

// shortenICEFailureTeardown makes the teardown grace period short enough
// for a test. The variable is shared, so callers must not run in parallel.
func shortenICEFailureTeardown(t *testing.T) {
	t.Helper()
	old := iceFailureTeardownDelay
	iceFailureTeardownDelay = 100 * time.Millisecond
	t.Cleanup(func() { iceFailureTeardownDelay = old })
}

// A browser that ends its DTLS session (close_notify) but keeps its
// WebSocket open must not stay in the room as a participant with dead
// tiles: the library closes the server's peer connection by itself
// (pion/webrtc/v4@v4.2.23 peerconnection.go:3088-3099), which the ICE state
// alone reports only as closed, so the hub must end the signaling
// connection too. Closing is not a failure, so nothing is counted.
func TestParticipantDTLSCloseNotifyEndsSignalingConnection(t *testing.T) {
	shortenICEFailureTeardown(t)
	hub, socketURL := newFourSeatHub(t, 5*time.Second)
	browser := joinDTLSTestBrowser(t, socketURL, nil)
	waitForPeerConnected(t, browser.peer)

	// Closing the peer connection sends close_notify before ICE stops
	// (peerconnection.go:2872-2877); the WebSocket stays open and keeps
	// answering pings.
	_ = browser.peer.Close()
	browser.awaitSignalingClosed(t, 5*time.Second, "the browser closed its DTLS session")
	if failures := hub.metrics.Snapshot().ConnectionFailures; failures != 0 {
		t.Fatalf("connection failures = %d, want 0 for a close", failures)
	}
}

var dtlsTestFingerprint = regexp.MustCompile(`(a=fingerprint:sha-256 )([0-9A-F]{2})`)

// A DTLS handshake that fails while ICE is connected (here: the offer
// carries a fingerprint that is not the browser's certificate's) leaves ICE
// connected, so the ICE handler alone never saw it. It must end the
// signaling connection, so the browser rebuilds instead of spending its ICE
// restarts on a transport that cannot recover, and be counted once.
func TestDTLSFailureWithICEConnectedEndsSignalingConnection(t *testing.T) {
	shortenICEFailureTeardown(t)
	hub, socketURL := newFourSeatHub(t, 5*time.Second)
	browser := joinDTLSTestBrowser(t, socketURL, func(sdp string) string {
		return dtlsTestFingerprint.ReplaceAllStringFunc(sdp, func(line string) string {
			match := dtlsTestFingerprint.FindStringSubmatch(line)
			if match[2] == "00" {
				return match[1] + "11"
			}
			return match[1] + "00"
		})
	})
	browser.awaitSignalingClosed(t, 5*time.Second, "the DTLS handshake failed")
	if failures := hub.metrics.Snapshot().ConnectionFailures; failures != 1 {
		t.Fatalf("connection failures = %d, want 1", failures)
	}
}
