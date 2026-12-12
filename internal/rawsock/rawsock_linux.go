//go:build linux && (amd64 || arm64)

package rawsock

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

var enabled = func() bool {
	switch os.Getenv(Env) {
	case "0", "false", "off":
		return false
	default:
		return true
	}
}()

// Enabled reports whether this process uses raw system calls.
func Enabled() bool { return enabled }

// errorNetwork returns the network name net puts in its errors for a
// connection ("udp4", "tcp" and so on, as it was opened): a write of the
// kind the connection refuses fails with that name before any system call.
func errorNetwork(probe func() error, fallback string) string {
	var opErr *net.OpError
	if errors.As(probe(), &opErr) && opErr.Net != "" {
		return opErr.Net
	}
	return fallback
}

// UDP sends and receives on one UDP socket.
type UDP struct {
	conn    *net.UDPConn
	raw     syscall.RawConn
	family  int
	network string
	sends   sync.Pool
	reads   sync.Pool
}

// NewUDP returns the raw path of conn, or nil when conn must be used through
// net.UDPConn: raw calls are switched off, or the socket's family cannot be
// read.
func NewUDP(conn *net.UDPConn) *UDP {
	if !enabled || conn == nil {
		return nil
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil
	}
	family := 0
	if err = raw.Control(func(fd uintptr) {
		if value, optErr := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_DOMAIN); optErr == nil {
			family = value
		}
	}); err != nil || (family != syscall.AF_INET && family != syscall.AF_INET6) {
		return nil
	}
	udp := &UDP{conn: conn, raw: raw, family: family}
	udp.network = errorNetwork(func() error {
		_, probeErr := conn.WriteToUDPAddrPort(nil, netip.AddrPort{})
		return probeErr
	}, "udp")
	udp.sends.New = func() any {
		send := &udpSend{}
		send.call = send.run
		return send
	}
	udp.reads.New = func() any {
		read := &udpRead{}
		read.call = read.run
		return read
	}
	return udp
}

// udpSend is one sendto. The method value handed to RawConn.Write is made
// once per udpSend, so a send allocates nothing.
type udpSend struct {
	payload []byte
	name    syscall.RawSockaddrInet6 // large enough for RawSockaddrInet4 too
	nameLen uintptr
	errno   syscall.Errno
	call    func(fd uintptr) bool
}

func (s *udpSend) run(fd uintptr) bool {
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
func (s *udpSend) setName(family int, addr netip.AddrPort) bool {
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

// WriteToAddrPort is net.UDPConn.WriteToUDPAddrPort.
func (u *UDP) WriteToAddrPort(payload []byte, addr netip.AddrPort) (int, error) {
	if len(payload) == 0 {
		return u.conn.WriteToUDPAddrPort(payload, addr)
	}
	send, _ := u.sends.Get().(*udpSend)
	if !send.setName(u.family, addr) {
		u.sends.Put(send)
		return u.conn.WriteToUDPAddrPort(payload, addr)
	}
	send.payload = payload
	send.errno = 0
	err := u.raw.Write(send.call)
	errno := send.errno
	send.payload = nil
	u.sends.Put(send)
	if err != nil {
		// The socket is closed or its write deadline passed.
		return 0, err
	}
	if errno != 0 {
		return 0, &net.OpError{
			Op: "write", Net: u.network, Source: u.conn.LocalAddr(), Addr: net.UDPAddrFromAddrPort(addr),
			Err: os.NewSyscallError("sendto", errno),
		}
	}
	return len(payload), nil
}

// udpRead is one recvfrom.
type udpRead struct {
	payload []byte
	name    syscall.RawSockaddrAny
	nameLen uint32
	n       int
	errno   syscall.Errno
	call    func(fd uintptr) bool
}

func (r *udpRead) run(fd uintptr) bool {
	for {
		r.nameLen = syscall.SizeofSockaddrAny
		n, _, errno := syscall.RawSyscall6(syscall.SYS_RECVFROM, fd,
			uintptr(unsafe.Pointer(unsafe.SliceData(r.payload))), uintptr(len(r.payload)), 0,
			uintptr(unsafe.Pointer(&r.name)), uintptr(unsafe.Pointer(&r.nameLen)))
		switch errno {
		case 0:
			r.n = int(n)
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

// source is the sender's address as net.UDPConn.ReadFromUDPAddrPort gives it.
func (r *udpRead) source() netip.AddrPort {
	switch r.name.Addr.Family {
	case syscall.AF_INET:
		name := (*syscall.RawSockaddrInet4)(unsafe.Pointer(&r.name))
		return netip.AddrPortFrom(netip.AddrFrom4(name.Addr), name.Port<<8|name.Port>>8)
	case syscall.AF_INET6:
		name := (*syscall.RawSockaddrInet6)(unsafe.Pointer(&r.name))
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
// in decimal when there is no such interface, as net's own zone lookup gives.
func zoneName(index uint32) string {
	if iface, err := net.InterfaceByIndex(int(index)); err == nil {
		return iface.Name
	}
	return strconv.FormatUint(uint64(index), 10)
}

// ReadFromAddrPort is net.UDPConn.ReadFromUDPAddrPort.
func (u *UDP) ReadFromAddrPort(payload []byte) (int, netip.AddrPort, error) {
	if len(payload) == 0 {
		return u.conn.ReadFromUDPAddrPort(payload)
	}
	read, _ := u.reads.Get().(*udpRead)
	read.payload = payload
	err := u.raw.Read(read.call)
	n, errno := read.n, read.errno
	var source netip.AddrPort
	if err == nil && errno == 0 {
		source = read.source()
	}
	read.payload = nil
	u.reads.Put(read)
	if err != nil {
		// The socket is closed or its read deadline passed.
		return 0, netip.AddrPort{}, err
	}
	if errno != 0 {
		return 0, netip.AddrPort{}, &net.OpError{
			Op: "read", Net: u.network, Source: u.conn.LocalAddr(), Err: os.NewSyscallError("recvfrom", errno),
		}
	}
	return n, source, nil
}

// stream is a TCP connection whose Read and Write make their system calls
// raw. Everything else is the connection's own.
type stream struct {
	net.Conn
	raw     syscall.RawConn
	network string
	ops     sync.Pool
}

// Stream returns conn with raw reads and writes when conn is a *net.TCPConn
// and raw calls are on, and conn itself otherwise.
func Stream(conn net.Conn) net.Conn {
	tcp, ok := conn.(*net.TCPConn)
	if !ok || !enabled {
		return conn
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		return conn
	}
	wrapped := &stream{Conn: conn, raw: raw, network: "tcp"}
	if local := conn.LocalAddr(); local != nil {
		wrapped.network = local.Network()
	}
	wrapped.ops.New = func() any {
		op := &streamOp{}
		op.read, op.write = op.runRead, op.runWrite
		return op
	}
	return wrapped
}

// streamOp is one Read or Write.
type streamOp struct {
	data  []byte
	done  int
	errno syscall.Errno
	read  func(fd uintptr) bool
	write func(fd uintptr) bool
}

func (o *streamOp) runRead(fd uintptr) bool {
	for {
		n, _, errno := syscall.RawSyscall(syscall.SYS_READ, fd,
			uintptr(unsafe.Pointer(unsafe.SliceData(o.data))), uintptr(len(o.data)))
		switch errno {
		case 0:
			o.done = int(n)
			o.errno = 0
			return true
		case syscall.EINTR:
			continue
		case syscall.EAGAIN:
			return false
		default:
			o.errno = errno
			return true
		}
	}
}

// runWrite writes all of the data, as net's Write does: what the socket does
// not take at once is written when the poller reports room, in the same
// Write, so writes from different goroutines never interleave.
func (o *streamOp) runWrite(fd uintptr) bool {
	for o.done < len(o.data) {
		rest := o.data[o.done:]
		n, _, errno := syscall.RawSyscall(syscall.SYS_WRITE, fd,
			uintptr(unsafe.Pointer(unsafe.SliceData(rest))), uintptr(len(rest)))
		switch errno {
		case 0:
			o.done += int(n)
		case syscall.EINTR:
		case syscall.EAGAIN:
			return false
		default:
			o.errno = errno
			return true
		}
	}
	return true
}

func (s *stream) Read(data []byte) (int, error) {
	if len(data) == 0 {
		return s.Conn.Read(data)
	}
	op, _ := s.ops.Get().(*streamOp)
	op.data, op.done, op.errno = data, 0, 0
	err := s.raw.Read(op.read)
	n, errno := op.done, op.errno
	op.data = nil
	s.ops.Put(op)
	if err != nil {
		// The connection is closed or its read deadline passed.
		return 0, err
	}
	if errno != 0 {
		return 0, &net.OpError{
			Op: "read", Net: s.network, Source: s.LocalAddr(), Addr: s.RemoteAddr(),
			Err: os.NewSyscallError("read", errno),
		}
	}
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

func (s *stream) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return s.Conn.Write(data)
	}
	op, _ := s.ops.Get().(*streamOp)
	op.data, op.done, op.errno = data, 0, 0
	err := s.raw.Write(op.write)
	n, errno := op.done, op.errno
	op.data = nil
	s.ops.Put(op)
	if err != nil {
		// The connection is closed or its write deadline passed; n is what
		// had been written by then.
		return n, err
	}
	if errno != 0 {
		return n, &net.OpError{
			Op: "write", Net: s.network, Source: s.LocalAddr(), Addr: s.RemoteAddr(),
			Err: os.NewSyscallError("write", errno),
		}
	}
	return n, nil
}
