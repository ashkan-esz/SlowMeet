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

// serverHelloDropper is a client-side network that loses the first datagram
// carrying a DTLS ServerHello, as a lossy link would lose the server's
// flight 4, and records when it did.
type serverHelloDropper struct {
	*stdnet.Net
	mu        sync.Mutex
	droppedAt time.Time
}

func (d *serverHelloDropper) ListenUDP(network string, laddr *net.UDPAddr) (transport.UDPConn, error) {
	conn, err := d.Net.ListenUDP(network, laddr)
	if err != nil {
		return nil, err
	}
	return &serverHelloDroppingConn{UDPConn: conn, dropper: d}, nil
}

func (d *serverHelloDropper) dropped() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.droppedAt
}

// dropOnce reports whether packet is the first ServerHello seen: a DTLS
// handshake record (content type 22) whose first handshake message is
// ServerHello (type 2), after the 13-byte record header.
func (d *serverHelloDropper) dropOnce(packet []byte) bool {
	if len(packet) <= 13 || packet[0] != 22 || packet[13] != 2 {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.droppedAt.IsZero() {
		return false
	}
	d.droppedAt = time.Now()
	return true
}

type serverHelloDroppingConn struct {
	transport.UDPConn
	dropper *serverHelloDropper
}

// ReadFrom is what the ICE candidates read with (third_party/pion-ice
// candidate_base.go, candidateBase.readPacket).
func (c *serverHelloDroppingConn) ReadFrom(buf []byte) (int, net.Addr, error) {
	for {
		n, addr, err := c.UDPConn.ReadFrom(buf)
		if err != nil || !c.dropper.dropOnce(buf[:n]) {
			return n, addr, err
		}
	}
}

// A lost DTLS flight 4 is recovered only by the server's retransmit timer:
// pion ignores the client's retransmitted ClientHello while it waits for
// flight 5 (dtls/v3@v3.1.10 flight4handler.go:37-40, handshaker.go:314-315).
// With dtls' 1 s default the connection would wait a full second; the
// server's shorter interval must bring it up well before that.
func TestPeerRecoversALostDTLSServerFlightQuickly(t *testing.T) {
	t.Parallel()
	base, err := stdnet.NewNet()
	if err != nil {
		t.Fatalf("create net: %v", err)
	}
	dropper := &serverHelloDropper{Net: base}
	var settings pion.SettingEngine
	settings.SetNet(dropper)
	settings.SetNetworkTypes([]pion.NetworkType{pion.NetworkTypeUDP4})
	// A browser retransmits its ClientHello on a timer scaled to the ICE
	// round trip; a short one here shows that this does not help.
	settings.SetDTLSRetransmissionInterval(50 * time.Millisecond)
	pair := connectStateTestPairWithClient(t, nil, settings)

	pair.awaitServerState(t, pion.PeerConnectionStateConnected,
		pion.PeerConnectionStateFailed, pion.PeerConnectionStateClosed)
	connectedAt := time.Now()
	droppedAt := dropper.dropped()
	if droppedAt.IsZero() {
		t.Fatal("no ServerHello was dropped; the test did not exercise a lost flight 4")
	}
	if recovery := connectedAt.Sub(droppedAt); recovery >= 700*time.Millisecond {
		t.Fatalf("the connection took %v after flight 4 was lost; want well under dtls' 1 s default", recovery)
	}
}
