// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

//go:build linux && (amd64 || arm64)

package ice

// Datagram sends and receives on a candidate's own UDP socket that do not
// pass through the Go scheduler's system call bookkeeping.
//
// net.UDPConn makes every sendto and recvmsg through syscall.Syscall6, which
// marks the P as "in a system call" around it. The first such call after the
// process was idle wakes the runtime's monitor thread (sysmon), which then
// polls every 20 microseconds until the process is idle again, and hands the
// P to another thread when a call takes longer than one poll. A media server
// is idle between packets, so that happens for every burst of packets: on a
// one-CPU virtual machine a five-person call woke the monitor thread about
// 1,750 times a second, three quarters of all the process's context
// switches, and a send that takes 25 microseconds was charged four times
// that (docs/vps-cpu-investigation-measurements.md).
//
// The socket is non-blocking, so sendto and recvmsg return at once whether
// or not they can make progress; waiting is done by the runtime's poller
// through syscall.RawConn, exactly as net.UDPConn does. Such a call does not
// need the bookkeeping, and syscall.RawSyscall6 makes it without. Everything
// else is unchanged: the same system calls with the same arguments, the same
// deadlines, the same locking between writers, the same errors.

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// rawUDPSyscallsEnv turns this file's path off when set to "0", "false" or
// "off": sends and receives then go through net.UDPConn as upstream's do.
const rawUDPSyscallsEnv = "MEDIA_RAW_SYSCALLS"

var rawUDPSyscallsEnabled = func() bool { //nolint:gochecknoglobals
	switch os.Getenv(rawUDPSyscallsEnv) {
	case "0", "false", "off":
		return false
	default:
		return true
	}
}()

// socketFamily returns the address family of conn's socket (AF_INET or
// AF_INET6), or 0 when it cannot be read.
func socketFamily(raw syscall.RawConn) int {
	family := 0
	if err := raw.Control(func(fd uintptr) {
		value, err := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_DOMAIN) //nolint:gosec // Unix file descriptors fit in int
		if err == nil {
			family = value
		}
	}); err != nil {
		return 0
	}

	return family
}

// socketNetwork returns the network name net.UDPConn puts in its errors for
// conn ("udp", "udp4" or "udp6", as it was opened). A write to no address
// fails with that name before any system call is made.
func socketNetwork(conn *net.UDPConn) string {
	_, err := conn.WriteToUDPAddrPort(nil, netip.AddrPort{})
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Net != "" {
		return opErr.Net
	}

	return "udp"
}

// rawUDPSend is one sendto. Its run method is the function handed to
// RawConn.Write; the method value is made once per rawUDPSend so that a send
// allocates nothing.
type rawUDPSend struct {
	payload []byte
	name    syscall.RawSockaddrInet6 // large enough for RawSockaddrInet4 too
	nameLen uintptr
	errno   syscall.Errno
	call    func(fd uintptr) bool
}

func (s *rawUDPSend) run(fd uintptr) bool {
	for {
		_, _, errno := syscall.RawSyscall6(syscall.SYS_SENDTO, fd,
			uintptr(unsafe.Pointer(unsafe.SliceData(s.payload))), uintptr(len(s.payload)), 0,
			uintptr(unsafe.Pointer(&s.name)), s.nameLen)
		switch errno {
		case syscall.EINTR:
			continue
		case syscall.EAGAIN:
			// Not writable now: the poller waits and calls run again.
			return false
		default:
			s.errno = errno

			return true
		}
	}
}

// setName writes addr as the socket address of a socket of the given family
// and reports whether it could: an address with a zone needs the interface
// table, and one the family cannot carry needs net.UDPConn's error.
func (s *rawUDPSend) setName(family int, addr netip.AddrPort) bool {
	ip := addr.Addr()
	port := addr.Port()
	switch family {
	case syscall.AF_INET:
		if !ip.Is4() {
			return false
		}
		name := (*syscall.RawSockaddrInet4)(unsafe.Pointer(&s.name))
		*name = syscall.RawSockaddrInet4{Family: syscall.AF_INET, Port: port<<8 | port>>8, Addr: ip.As4()}
		s.nameLen = syscall.SizeofSockaddrInet4

		return true
	case syscall.AF_INET6:
		if !ip.IsValid() || ip.Zone() != "" {
			return false
		}
		// An IPv4 destination on an IPv6 socket is sent as the IPv4-mapped
		// address, as net.UDPConn does; As16 maps it.
		s.name = syscall.RawSockaddrInet6{Family: syscall.AF_INET6, Port: port<<8 | port>>8, Addr: ip.As16()}
		s.nameLen = syscall.SizeofSockaddrInet6

		return true
	default:
		return false
	}
}

// rawUDPSender sends on one socket. Writers on different goroutines share
// it: each takes its own rawUDPSend, and RawConn.Write serialises them as
// net.UDPConn's write lock does.
type rawUDPSender struct {
	conn    *net.UDPConn
	raw     syscall.RawConn
	family  int
	network string
	sends   sync.Pool
}

// newUDPSender returns the raw sender for conn, or nil when conn must be
// written through net.UDPConn.
func newUDPSender(conn *net.UDPConn) func([]byte, netip.AddrPort) (int, error) {
	if !rawUDPSyscallsEnabled {
		return nil
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil
	}
	family := socketFamily(raw)
	if family != syscall.AF_INET && family != syscall.AF_INET6 {
		return nil
	}
	sender := &rawUDPSender{conn: conn, raw: raw, family: family, network: socketNetwork(conn)}
	sender.sends.New = func() any {
		send := &rawUDPSend{}
		send.call = send.run

		return send
	}

	return sender.writeTo
}

func (s *rawUDPSender) writeTo(payload []byte, addr netip.AddrPort) (int, error) {
	if len(payload) == 0 {
		return s.conn.WriteToUDPAddrPort(payload, addr)
	}
	send, _ := s.sends.Get().(*rawUDPSend)
	if !send.setName(s.family, addr) {
		s.sends.Put(send)

		return s.conn.WriteToUDPAddrPort(payload, addr)
	}
	send.payload = payload
	send.errno = 0
	err := s.raw.Write(send.call)
	errno := send.errno
	send.payload = nil
	s.sends.Put(send)
	if err != nil {
		// The socket is closed or its write deadline passed.
		return 0, err
	}
	if errno != 0 {
		return 0, &net.OpError{
			Op: "write", Net: s.network, Source: s.conn.LocalAddr(), Addr: net.UDPAddrFromAddrPort(addr),
			Err: os.NewSyscallError("sendto", errno),
		}
	}

	return len(payload), nil
}

// rawUDPReceive is the recvmsg state of one reader. A candidate has a single
// read loop, so one is kept for the life of the reader.
type rawUDPReceive struct {
	conn    *net.UDPConn
	raw     syscall.RawConn
	network string
	payload []byte
	control []byte
	name    syscall.RawSockaddrAny
	message syscall.Msghdr
	vector  syscall.Iovec
	n       int
	errno   syscall.Errno
	call    func(fd uintptr) bool
	batch   *rawUDPBatch // with MEDIA_RECV_BATCH (raw_udp_batch_linux.go), made on the first read
}

func (r *rawUDPReceive) run(fd uintptr) bool {
	for {
		r.vector.Base = unsafe.SliceData(r.payload)
		r.vector.SetLen(len(r.payload))
		r.message = syscall.Msghdr{
			Name: (*byte)(unsafe.Pointer(&r.name)), Namelen: syscall.SizeofSockaddrAny,
			Iov: &r.vector, Iovlen: 1,
		}
		if len(r.control) > 0 {
			r.message.Control = unsafe.SliceData(r.control)
			r.message.SetControllen(len(r.control))
		}
		n, _, errno := syscall.RawSyscall(syscall.SYS_RECVMSG, fd, uintptr(unsafe.Pointer(&r.message)), 0)
		switch errno {
		case 0:
			r.n = int(n) //nolint:gosec // A datagram's length fits in int.
			r.errno = 0

			return true
		case syscall.EINTR:
			continue
		case syscall.EAGAIN:
			// Nothing queued: the poller waits and calls run again.
			return false
		default:
			r.errno = errno

			return true
		}
	}
}

// newUDPMessageReader returns a function with the results of
// net.UDPConn.ReadMsgUDPAddrPort for conn.
func newUDPMessageReader(conn *net.UDPConn) func(payload, control []byte) (int, int, int, netip.AddrPort, error) {
	if !rawUDPSyscallsEnabled {
		return conn.ReadMsgUDPAddrPort
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return conn.ReadMsgUDPAddrPort
	}
	receive := &rawUDPReceive{conn: conn, raw: raw, network: socketNetwork(conn)}
	receive.call = receive.run

	return receive.read
}

func (r *rawUDPReceive) read(payload, control []byte) (int, int, int, netip.AddrPort, error) {
	if len(payload) == 0 {
		return r.conn.ReadMsgUDPAddrPort(payload, control)
	}
	if rawUDPBatchSize > 1 {
		if r.batch == nil {
			r.batch = newRawUDPBatch(rawUDPBatchSize, len(payload), len(control))
		}

		return r.readBatched(payload, control)
	}
	r.payload, r.control = payload, control
	err := r.raw.Read(r.call)
	r.payload, r.control = nil, nil
	if err != nil {
		// The socket is closed or its read deadline passed.
		return 0, 0, 0, netip.AddrPort{}, err
	}
	if r.errno != 0 {
		return 0, 0, 0, netip.AddrPort{}, r.recvError("recvmsg", r.errno)
	}

	return r.n, int(r.message.Controllen), int(r.message.Flags), sockaddrToAddrPort(&r.name), nil //nolint:gosec // Both fit in int.
}

// recvError is the error net.UDPConn.ReadMsgUDPAddrPort gives for errno.
func (r *rawUDPReceive) recvError(call string, errno syscall.Errno) error {
	return &net.OpError{
		Op: "read", Net: r.network, Source: r.conn.LocalAddr(), Err: os.NewSyscallError(call, errno),
	}
}

// sockaddrToAddrPort is the sender's address in raw as
// net.UDPConn.ReadMsgUDPAddrPort gives it.
func sockaddrToAddrPort(raw *syscall.RawSockaddrAny) netip.AddrPort {
	switch raw.Addr.Family {
	case syscall.AF_INET:
		name := (*syscall.RawSockaddrInet4)(unsafe.Pointer(raw))

		return netip.AddrPortFrom(netip.AddrFrom4(name.Addr), name.Port<<8|name.Port>>8)
	case syscall.AF_INET6:
		name := (*syscall.RawSockaddrInet6)(unsafe.Pointer(raw))
		ip := netip.AddrFrom16(name.Addr)
		if name.Scope_id != 0 {
			ip = ip.WithZone(zoneName(name.Scope_id))
		}

		return netip.AddrPortFrom(ip, name.Port<<8|name.Port>>8)
	default:
		return netip.AddrPort{}
	}
}

// zoneName is the name of the interface with the given index, or the index
// in decimal when there is no such interface, as the net package's own zone
// lookup gives. Like that lookup it reads the names from a table refreshed at
// most once per zoneCacheMaxAge: listing the interfaces is a netlink dump, and
// every datagram from a link-local IPv6 source needs a name. Before the
// table, anyone on the server's link could make it list them once per
// datagram sent to a media port.
func zoneName(index uint32) string {
	if name, ok := zoneCache.lookup(index, time.Now()); ok {
		return name
	}

	return strconv.FormatUint(uint64(index), 10)
}

// zoneCacheMaxAge is how old the interface table may get before a lookup
// reads it again; the net package uses the same.
const zoneCacheMaxAge = 60 * time.Second

var zoneCache = &zoneNameCache{list: net.Interfaces} //nolint:gochecknoglobals

type zoneNameCache struct {
	list func() ([]net.Interface, error)

	mu        sync.RWMutex
	names     map[uint32]string
	refreshed time.Time
}

// lookup returns the name of the interface with the given index. A miss
// rereads the table only when it is older than zoneCacheMaxAge, so an index
// with no interface costs no dump per datagram either.
func (c *zoneNameCache) lookup(index uint32, now time.Time) (string, bool) {
	c.mu.RLock()
	name, ok := c.names[index]
	fresh := !c.refreshed.IsZero() && now.Sub(c.refreshed) < zoneCacheMaxAge
	c.mu.RUnlock()
	if fresh {
		return name, ok
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refreshed.IsZero() || now.Sub(c.refreshed) >= zoneCacheMaxAge {
		c.refreshed = now
		if ifaces, err := c.list(); err == nil {
			names := make(map[uint32]string, len(ifaces))
			for _, iface := range ifaces {
				names[uint32(iface.Index)] = iface.Name //nolint:gosec // interface indexes are positive int32
			}
			c.names = names
		}
	}
	name, ok = c.names[index]

	return name, ok
}
