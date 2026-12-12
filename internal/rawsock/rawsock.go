// Package rawsock reads and writes sockets with system calls that do not
// pass through the Go scheduler's system call bookkeeping.
//
// net makes each read and write through syscall.Syscall, which marks the
// processor as "in a system call" around it. The first such call after the
// process was idle wakes the runtime's monitor thread, which then polls
// every 20 microseconds until the process is idle again, and hands the
// processor to another thread when a call outlasts one poll. A media relay
// is idle between packets, so that happens for almost every packet
// (docs/vps-cpu-investigation-measurements.md).
//
// The sockets are non-blocking, so the calls return at once whether or not
// they can make progress, and waiting is done by the runtime's poller
// through syscall.RawConn exactly as net does it. Such a call does not need
// the bookkeeping, and syscall.RawSyscall makes it without. The system
// calls, their arguments, deadlines, the lock between writers and the errors
// are those of net.
//
// The patched pion/ice carries the same code for the SFU's own media sockets
// (third_party/pion-ice/raw_udp_linux.go); this package serves the built-in
// TURN relay. Both read Env.
package rawsock

import (
	"net"
	"net/netip"
)

// AddrPortOf returns addr as a netip.AddrPort for WriteToAddrPort, and false
// for an address that needs net's own conversion (a zone, a port out of
// range, an IP of an odd length). An IPv4 address is returned as one whether
// its slice is 4 or 16 bytes long, as net sends it.
func AddrPortOf(addr *net.UDPAddr) (netip.AddrPort, bool) {
	if addr == nil || addr.Zone != "" || addr.Port < 0 || addr.Port > 0xFFFF {
		return netip.AddrPort{}, false
	}
	port := uint16(addr.Port)
	if ip4 := addr.IP.To4(); ip4 != nil {
		return netip.AddrPortFrom(netip.AddrFrom4([4]byte(ip4)), port), true
	}
	if len(addr.IP) == net.IPv6len {
		return netip.AddrPortFrom(netip.AddrFrom16([16]byte(addr.IP)), port), true
	}
	return netip.AddrPort{}, false
}

// Env switches raw system calls off when set to "0", "false" or "off":
// every socket is then read and written through net.
const Env = "MEDIA_RAW_SYSCALLS"
