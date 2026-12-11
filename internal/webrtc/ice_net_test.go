package webrtc

import (
	"net"
	"testing"
)

// The agent reads ECN marks and addresses without allocating only from a
// socket whose concrete type is *net.UDPConn (third_party/pion-ice
// ecn_unix.go and addr.go), so the network must hand back the socket the
// standard library made, not a wrapper.
func TestICENetReturnsUnwrappedUDPSockets(t *testing.T) {
	t.Parallel()
	network, err := newICENet()
	if err != nil {
		t.Fatalf("create ICE network: %v", err)
	}
	listened, err := network.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer listened.Close()
	if _, ok := listened.(*net.UDPConn); !ok {
		t.Fatalf("ListenUDP returned %T, want *net.UDPConn", listened)
	}
	packet, err := network.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer packet.Close()
	if _, ok := packet.(*net.UDPConn); !ok {
		t.Fatalf("ListenPacket returned %T, want *net.UDPConn", packet)
	}
}
