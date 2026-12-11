//go:build !(linux && (amd64 || arm64))

package rawsock

import (
	"net"
	"net/netip"
)

// Enabled reports whether this process uses raw system calls: never on this
// platform.
func Enabled() bool { return false }

// UDP has no raw path on this platform; NewUDP always returns nil.
type UDP struct{ conn *net.UDPConn }

// NewUDP returns nil: the socket is used through net.UDPConn.
func NewUDP(*net.UDPConn) *UDP { return nil }

// WriteToAddrPort is net.UDPConn.WriteToUDPAddrPort.
func (u *UDP) WriteToAddrPort(payload []byte, addr netip.AddrPort) (int, error) {
	return u.conn.WriteToUDPAddrPort(payload, addr)
}

// ReadFromAddrPort is net.UDPConn.ReadFromUDPAddrPort.
func (u *UDP) ReadFromAddrPort(payload []byte) (int, netip.AddrPort, error) {
	return u.conn.ReadFromUDPAddrPort(payload)
}

// Stream returns conn itself.
func Stream(conn net.Conn) net.Conn { return conn }
