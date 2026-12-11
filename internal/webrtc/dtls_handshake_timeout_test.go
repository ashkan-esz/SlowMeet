package webrtc

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
	pion "github.com/pion/webrtc/v4"
)

// dtlsBlocker is a client-side network that drops every DTLS datagram it
// receives and passes everything else, as a middlebox that lets STUN
// through but blocks DTLS would: ICE connects and stays up, and the
// server's handshake never hears back. It records when it first dropped one.
type dtlsBlocker struct {
	*stdnet.Net
	mu        sync.Mutex
	droppedAt time.Time
}

func (b *dtlsBlocker) ListenUDP(network string, laddr *net.UDPAddr) (transport.UDPConn, error) {
	conn, err := b.Net.ListenUDP(network, laddr)
	if err != nil {
		return nil, err
	}
	return &dtlsBlockingConn{UDPConn: conn, blocker: b}, nil
}

func (b *dtlsBlocker) firstDrop() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.droppedAt
}

// drop reports whether packet is DTLS: its first byte is in 20..63
// (RFC 7983 section 7, which is how pion's mux tells it from STUN and SRTP).
func (b *dtlsBlocker) drop(packet []byte) bool {
	if len(packet) == 0 || packet[0] < 20 || packet[0] > 63 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.droppedAt.IsZero() {
		b.droppedAt = time.Now()
	}
	return true
}

type dtlsBlockingConn struct {
	transport.UDPConn
	blocker *dtlsBlocker
}

// ReadFrom is what the ICE candidates read with (third_party/pion-ice
// candidate_base.go, candidateBase.readPacket).
func (c *dtlsBlockingConn) ReadFrom(buf []byte) (int, net.Addr, error) {
	for {
		n, addr, err := c.UDPConn.ReadFrom(buf)
		if err != nil || !c.blocker.drop(buf[:n]) {
			return n, addr, err
		}
	}
}

// setDTLSHandshakeTimeout shortens dtlsHandshakeTimeout for one test. Peers
// read it when they are created, so a test that sets it must not be
// parallel: Go runs parallel tests only after the sequential ones finish.
func setDTLSHandshakeTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	previous := dtlsHandshakeTimeout
	dtlsHandshakeTimeout = timeout
	t.Cleanup(func() { dtlsHandshakeTimeout = previous })
}

// With ICE up and DTLS blocked, pion/dtls would retransmit flight 4 forever
// and the server's transport would never fail, so the hub never ended the
// session. The handshake deadline must turn that into a DTLS failure
// reported with ICE connected. The deadline counts from the start of the
// handshake, not from the peer's creation: the offer is held for longer
// than the deadline before ICE can start, and the handshake must still get
// its full time.
func TestPeerReportsDTLSFailureWhenTheHandshakeNeverCompletes(t *testing.T) {
	const timeout = time.Second
	setDTLSHandshakeTimeout(t, timeout)
	base, err := stdnet.NewNet()
	if err != nil {
		t.Fatalf("create net: %v", err)
	}
	blocker := &dtlsBlocker{Net: base}
	var settings pion.SettingEngine
	settings.SetNet(blocker)
	settings.SetNetworkTypes([]pion.NetworkType{pion.NetworkTypeUDP4})
	holdOffer := func(sdp string) string {
		time.Sleep(timeout + timeout/2)
		return sdp
	}
	pair := connectStateTestPairWithClient(t, holdOffer, settings)

	var failedAt time.Time
	select {
	case iceConnected := <-pair.dtlsFailures:
		failedAt = time.Now()
		if !iceConnected {
			t.Fatal("DTLS failure reported with ICE not connected")
		}
	case <-time.After(timeout + 5*time.Second):
		t.Fatalf("no DTLS failure %v after negotiation with every DTLS datagram dropped; server DTLS transport is %s",
			timeout+5*time.Second, pair.server.Connection().SCTP().Transport().State())
	}
	if !pair.server.DTLSFailed() {
		t.Fatal("DTLSFailed = false after the handshake timed out")
	}
	// The server's first flight reaches the client a round trip after its
	// handshake starts, so the failure comes about the whole deadline after
	// the first drop. Counted from the peer's creation, the deadline would
	// have run out while the offer was held and failed the handshake at once.
	droppedAt := blocker.firstDrop()
	if droppedAt.IsZero() {
		t.Fatal("no DTLS datagram was dropped; the server never sent its flight")
	}
	if gap := failedAt.Sub(droppedAt); gap < timeout-timeout/4 {
		t.Fatalf("handshake failed %v after the server's first flight; want about the %v deadline", gap, timeout)
	}
}

// The deadline applies to the handshake only: a handshake that completes in
// time connects as before, and the connection outlives the deadline.
func TestPeerDTLSHandshakeDeadlineLeavesACompletedHandshakeAlone(t *testing.T) {
	const timeout = time.Second
	setDTLSHandshakeTimeout(t, timeout)
	pair := connectStateTestPair(t, nil)
	pair.awaitServerState(t, pion.PeerConnectionStateConnected,
		pion.PeerConnectionStateFailed, pion.PeerConnectionStateClosed)

	select {
	case o := <-pair.states:
		t.Fatalf("server connection became %s after connecting", o.state)
	case <-pair.dtlsFailures:
		t.Fatal("a completed handshake was reported as a DTLS failure")
	case <-time.After(timeout + timeout/2):
	}
	if state := pair.server.Connection().SCTP().Transport().State(); state != pion.DTLSTransportStateConnected {
		t.Fatalf("server DTLS transport is %s past the deadline, want connected", state)
	}
}
