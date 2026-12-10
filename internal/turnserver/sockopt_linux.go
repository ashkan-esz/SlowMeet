//go:build linux

package turnserver

import (
	"net"
	"syscall"
	"time"
)

// tcpUserTimeout is TCP_USER_TIMEOUT from <linux/tcp.h>. The syscall package
// does not define it for every architecture; the value is the same on all.
const tcpUserTimeout = 0x12

// tcpNotSentLowat is TCP_NOTSENT_LOWAT from <linux/tcp.h> (Linux 3.12 and
// later), which the syscall package does not define either.
const tcpNotSentLowat = 0x19

// setStreamUserTimeout sets, on an accepted TCP connection, how long data
// sent to the client may stay unacknowledged before the kernel gives the
// connection up. A connection that is not a TCP socket is left alone.
func setStreamUserTimeout(conn net.Conn, timeout time.Duration) error {
	return setTCPOption(conn, tcpUserTimeout, int(timeout.Milliseconds()))
}

// setStreamNotSentLowat limits, on an accepted TCP connection, how many bytes
// may wait in the send buffer without having been sent yet. Once that many
// wait, the kernel reports the socket unwritable and sendmsg returns EAGAIN
// (sk_stream_memory_free consults tcp_stream_memory_free), so Go's Write
// waits for the poller instead of queueing more. A connection that is not a
// TCP socket is left alone.
func setStreamNotSentLowat(conn net.Conn, bytes int) error {
	return setTCPOption(conn, tcpNotSentLowat, bytes)
}

// setTCPOption sets an IPPROTO_TCP option on conn if it is a TCP socket.
func setTCPOption(conn net.Conn, option, value int) error {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return nil
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		return err
	}
	var optionErr error
	if err := raw.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, option, value)
	}); err != nil {
		return err
	}
	return optionErr
}

// udpReadBufferSize returns the receive buffer size the kernel reports for
// conn (on Linux, twice what was granted: it counts its own bookkeeping), or
// zero if it cannot be read.
func udpReadBufferSize(conn *net.UDPConn) int {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0
	}
	size := 0
	if err := raw.Control(func(fd uintptr) {
		size, _ = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF)
	}); err != nil {
		return 0
	}
	return size
}
