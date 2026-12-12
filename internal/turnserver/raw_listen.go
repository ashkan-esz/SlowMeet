package turnserver

import (
	"net"

	"SlowMeet/internal/rawsock"
)

// udpListenConn is a TURN/UDP listen socket as the TURN library uses it,
// read and written without the scheduler's system call bookkeeping
// (internal/rawsock). The library calls ReadFrom, WriteTo and LocalAddr
// only; everything else is the socket's own.
type udpListenConn struct {
	net.PacketConn
	raw *rawsock.UDP
}

// rawUDPListenConn returns conn for the TURN library: wrapped when it is a
// UDP socket with a raw path, and as it is otherwise.
func rawUDPListenConn(conn net.PacketConn) net.PacketConn {
	udp, ok := conn.(*net.UDPConn)
	if !ok {
		return conn
	}
	raw := rawsock.NewUDP(udp)
	if raw == nil {
		return conn
	}
	return &udpListenConn{PacketConn: conn, raw: raw}
}

// ReadFrom returns what net.UDPConn.ReadFrom returns: the source as a
// *net.UDPAddr, and a nil address with an error.
func (c *udpListenConn) ReadFrom(buffer []byte) (int, net.Addr, error) {
	n, source, err := c.raw.ReadFromAddrPort(buffer)
	if err != nil {
		return n, nil, err
	}
	return n, net.UDPAddrFromAddrPort(source), nil
}

func (c *udpListenConn) WriteTo(payload []byte, destination net.Addr) (int, error) {
	if udp, ok := destination.(*net.UDPAddr); ok {
		if target, ok := rawsock.AddrPortOf(udp); ok {
			return c.raw.WriteToAddrPort(payload, target)
		}
	}
	return c.PacketConn.WriteTo(payload, destination)
}
