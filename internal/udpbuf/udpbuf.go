// Package udpbuf sizes the kernel receive buffer of the server's UDP media
// sockets: the built-in TURN relay's listen sockets and the SFU's ICE
// sockets. Each is read by a single goroutine, so whatever arrives while
// that goroutine is not scheduled queues in the kernel, and what does not
// fit is dropped before the server sees it. The default buffer
// (net.core.rmem_default, about 208 KB) holds only a few dozen milliseconds
// of a busy socket.
package udpbuf

import "net"

// ReadBuffer is the receive buffer asked for on each socket.
//
// Linux grants the request up to net.core.rmem_max and gives the socket
// twice what it granted, the extra covering its own per-packet bookkeeping;
// that doubled size is what it reports back. A host that leaves rmem_max at
// its default of 212992 grants 212992, so the socket gets 425984 (about
// 416 KB); setting net.core.rmem_max to 2097152 or more grants the full
// size, reported as 4194304. Memory is taken only while datagrams are
// queued.
const ReadBuffer = 2 << 20

// Raise asks for ReadBuffer on conn and returns the size the kernel reports
// afterwards, zero if it cannot be read. A refusal is not an error: the
// socket keeps the buffer it had.
func Raise(conn *net.UDPConn) int {
	_ = conn.SetReadBuffer(ReadBuffer)
	return Size(conn)
}
