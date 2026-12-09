package webrtc

import (
	"regexp"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

type observedState struct {
	state          pion.PeerConnectionState
	closedByServer bool
}

// stateTestPair is a server Peer negotiated with a pion client, with what
// the server reported: every connection state, with what ClosedByServer
// said at that moment (which is when the hub's handler reads it), and every
// DTLS failure.
type stateTestPair struct {
	server       *Peer
	client       *pion.PeerConnection
	states       chan observedState
	dtlsFailures chan bool
}

// connectStateTestPair negotiates a pion client (offering, as the browser
// does) with a server Peer, with candidates in the descriptions. offerSDP
// may rewrite the offer on its way to the server. The handlers are set
// before negotiation, so no report is missed.
func connectStateTestPair(t *testing.T, offerSDP func(string) string) *stateTestPair {
	t.Helper()
	server, err := NewPeer(nil)
	if err != nil {
		t.Fatalf("create server peer: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	pair := &stateTestPair{server: server, states: make(chan observedState, 16), dtlsFailures: make(chan bool, 4)}
	server.OnConnectionStateChange(func(state pion.PeerConnectionState) {
		pair.states <- observedState{state: state, closedByServer: server.ClosedByServer()}
	})
	server.OnDTLSFailure(func(iceConnected bool) { pair.dtlsFailures <- iceConnected })
	client, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create client peer: %v", err)
	}
	pair.client = client
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.AddTransceiverFromKind(pion.RTPCodecTypeAudio,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatalf("add client transceiver: %v", err)
	}
	offer, err := client.CreateOffer(nil)
	if err != nil {
		t.Fatalf("client offer: %v", err)
	}
	clientGathered := pion.GatheringCompletePromise(client)
	if err := client.SetLocalDescription(offer); err != nil {
		t.Fatalf("client set offer: %v", err)
	}
	<-clientGathered
	sdp := client.LocalDescription().SDP
	if offerSDP != nil {
		sdp = offerSDP(sdp)
	}
	if err := server.SetRemoteOffer(sdp); err != nil {
		t.Fatalf("server set offer: %v", err)
	}
	serverGathered := pion.GatheringCompletePromise(server.Connection())
	if _, err := server.CreateAnswer(); err != nil {
		t.Fatalf("server answer: %v", err)
	}
	<-serverGathered
	if err := client.SetRemoteDescription(*server.Connection().LocalDescription()); err != nil {
		t.Fatalf("client set answer: %v", err)
	}
	return pair
}

// awaitServerState returns the first reported state equal to want, failing
// the test on one equal to refuse or after a few seconds.
func (p *stateTestPair) awaitServerState(t *testing.T, want pion.PeerConnectionState, refuse ...pion.PeerConnectionState) observedState {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case o := <-p.states:
			for _, state := range refuse {
				if o.state == state {
					t.Fatalf("server connection became %s", o.state)
				}
			}
			if o.state == want {
				return o
			}
		case <-deadline:
			t.Fatalf("server connection did not become %s", want)
		}
	}
}

// The server must tell a close it asked for from one the library made
// because the participant sent DTLS close_notify: only the second leaves a
// participant whose signaling connection the hub has to end.
func TestPeerReportsWhoClosedTheConnection(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		serverCloses bool
	}{
		{name: "participant sends close_notify", serverCloses: false},
		{name: "server closes", serverCloses: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			pair := connectStateTestPair(t, nil)
			pair.awaitServerState(t, pion.PeerConnectionStateConnected)
			// The client sends close_notify only once its own handshake has
			// completed (pion/dtls/v3@v3.1.10 conn.go:1441-1445), which can
			// be a moment after the server's.
			deadline := time.Now().Add(10 * time.Second)
			for pair.client.ConnectionState() != pion.PeerConnectionStateConnected {
				if time.Now().After(deadline) {
					t.Fatalf("client connection is %s, not connected", pair.client.ConnectionState())
				}
				time.Sleep(5 * time.Millisecond)
			}
			if test.serverCloses {
				_ = pair.server.Close()
			} else {
				// A client close sends close_notify before it stops ICE
				// (pion/webrtc/v4@v4.2.23 peerconnection.go:2872-2877).
				_ = pair.client.Close()
			}
			closed := pair.awaitServerState(t, pion.PeerConnectionStateClosed)
			if closed.closedByServer != test.serverCloses {
				t.Fatalf("closed state reported with ClosedByServer = %v, want %v", closed.closedByServer, test.serverCloses)
			}
			if pair.server.DTLSFailed() {
				t.Fatal("a closed connection reported a DTLS failure")
			}
			select {
			case <-pair.dtlsFailures:
				t.Fatal("a closed connection reported a DTLS failure")
			default:
			}
		})
	}
}

var fingerprintLine = regexp.MustCompile(`(a=fingerprint:sha-256 )([0-9A-F]{2})`)

// corruptFingerprint changes the first byte of the offered certificate
// fingerprint, so the server refuses the client's certificate and its DTLS
// handshake fails after ICE connected.
func corruptFingerprint(sdp string) string {
	return fingerprintLine.ReplaceAllStringFunc(sdp, func(line string) string {
		match := fingerprintLine.FindStringSubmatch(line)
		replacement := "00"
		if match[2] == replacement {
			replacement = "11"
		}
		return match[1] + replacement
	})
}

// A DTLS handshake that fails while ICE is connected never shows in the ICE
// state, and the library then closes the connection by itself, so neither
// the transport's state nor the connection's tells it from a close_notify
// afterwards. The peer latches and reports it.
func TestPeerReportsDTLSFailureWhileICEConnected(t *testing.T) {
	t.Parallel()
	pair := connectStateTestPair(t, corruptFingerprint)
	closed := pair.awaitServerState(t, pion.PeerConnectionStateClosed, pion.PeerConnectionStateConnected)
	if closed.closedByServer {
		t.Fatal("the library's close after the failed handshake was reported as the server's")
	}
	select {
	case iceConnected := <-pair.dtlsFailures:
		if !iceConnected {
			t.Fatal("DTLS failure reported with ICE not connected")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DTLS failure was not reported")
	}
	if !pair.server.DTLSFailed() {
		t.Fatal("DTLSFailed = false after the handshake failed")
	}
}
