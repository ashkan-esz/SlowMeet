package webrtc

import (
	"fmt"
	"net"
	"strings"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"

	"SlowMeet/internal/udpbuf"
)

// iceNet is the network a peer's ICE agent opens its sockets through. It is
// pion's standard one, except that every UDP socket asks for
// udpbuf.ReadBuffer as its kernel receive buffer. Each socket carries one
// participant's whole uplink and is read by a single goroutine
// (third_party/pion-ice candidate_base.go, recvLoop), so with the default
// buffer a stall of a few dozen milliseconds on a busy screen share drops
// datagrams in the kernel, which NACK then has to repair.
//
// The sockets are returned as the *net.UDPConn the standard library made,
// never wrapped: the agent reads ECN marks and addresses without allocating
// only from that concrete type (third_party/pion-ice ecn_unix.go,
// newECNPacketReader, and addr.go, asAddrPortReaderWriter), and a wrapper
// would silently turn both off.
//
// Each peer gets its own, as pion makes one per agent when none is set:
// stdnet lists the host's interfaces when it is made and keeps that list,
// so one made at startup would gather on the addresses the host had then.
type iceNet struct {
	*stdnet.Net
}

var _ transport.Net = (*iceNet)(nil)

func newICENet() (*iceNet, error) {
	base, err := stdnet.NewNet()
	if err != nil {
		return nil, err
	}
	return &iceNet{Net: base}, nil
}

// ListenUDP opens the agent's host and server-reflexive sockets
// (third_party/pion-ice net.go, listenUDPInPortRange).
func (n *iceNet) ListenUDP(network string, laddr *net.UDPAddr) (transport.UDPConn, error) {
	conn, err := n.Net.ListenUDP(network, laddr)
	if err != nil {
		return nil, err
	}
	if udp, ok := conn.(*net.UDPConn); ok {
		raiseReadBuffer(udp)
	}
	return conn, nil
}

// ListenPacket opens the agent's socket to a TURN server over UDP
// (third_party/pion-ice gather.go, gatherCandidatesRelay), which carries all
// of a relayed pair's media.
func (n *iceNet) ListenPacket(network, address string) (net.PacketConn, error) {
	conn, err := n.Net.ListenPacket(network, address)
	if err != nil {
		return nil, err
	}
	if udp, ok := conn.(*net.UDPConn); ok && strings.HasPrefix(network, "udp") {
		raiseReadBuffer(udp)
	}
	return conn, nil
}

// raiseReadBuffer asks for the larger buffer on a new socket. It does not
// read the result back: that would cost a system call on every socket a
// peer opens, and ICEUDPReadBuffer reports it once at startup instead. A
// refusal leaves the socket with the buffer it had.
func raiseReadBuffer(conn *net.UDPConn) {
	_ = conn.SetReadBuffer(udpbuf.ReadBuffer)
}

// ICEUDPReadBuffer opens one loopback UDP socket the way a peer's ICE agent
// does and returns the receive buffer size the kernel reports for it (on
// Linux twice what it granted), zero if it cannot be read. The size depends
// only on the host's limits, so the server logs it once at startup instead
// of for every socket.
func ICEUDPReadBuffer() (int, error) {
	network, err := newICENet()
	if err != nil {
		return 0, fmt.Errorf("create ICE network: %w", err)
	}
	conn, err := network.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return 0, fmt.Errorf("open UDP socket: %w", err)
	}
	defer conn.Close()
	udp, ok := conn.(*net.UDPConn)
	if !ok {
		return 0, nil
	}
	return udpbuf.Size(udp), nil
}
