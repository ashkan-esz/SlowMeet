// Package netroute answers which local address this host sends from. The SFU
// and the built-in TURN relay both need it behind 1:1 NAT, where the public
// address is not on any interface and the NAT delivers to the address of the
// route out; asking the same question the same way keeps the two in agreement
// about where the SFU's media sockets are.
package netroute

import "net"

// SourceIPv4 returns the local IPv4 address the kernel would send from to
// reach target, or nil when there is no route. A nil target asks for the
// default route. Connecting a UDP socket only consults the routing table;
// nothing is sent.
func SourceIPv4(target net.IP) net.IP {
	if target == nil || target.To4() == nil {
		target = net.IPv4(192, 0, 2, 1) // TEST-NET-1: routed like any public address
	}
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: target, Port: 9})
	if err != nil {
		return nil
	}
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	_ = conn.Close()
	if !ok || local.IP.To4() == nil || local.IP.IsUnspecified() {
		return nil
	}
	return local.IP.To4()
}
