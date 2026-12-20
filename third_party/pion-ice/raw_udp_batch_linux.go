// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

//go:build linux && (amd64 || arm64)

package ice

// Batched receive (prototype, off unless MEDIA_RECV_BATCH is set): one
// recvmmsg takes every datagram already queued on the socket, up to the batch
// size, and the candidate's read loop is then served from that queue without
// a system call per datagram.
//
// A candidate's read loop wakes when its socket becomes readable, reads one
// datagram, hands it on and reads again, until a read finds the socket empty
// and the loop parks in the poller. The datagrams of a video frame arrive
// microseconds apart, so a wake usually finds several queued: one recvmsg per
// datagram plus the one that finds the socket empty. With a batch it is one
// recvmmsg for all of them plus that last one. Nothing waits for a batch to
// fill: recvmmsg returns what is queued at once (the socket is non-blocking),
// so no datagram is delivered later than it would have been.
//
// Each datagram is copied once more, from the batch's buffer to the caller's,
// which is far cheaper than a system call. A datagram longer than the caller's
// buffer is cut and reported with MSG_TRUNC, as recvmsg does; the batch's
// buffers are as long as the caller's first buffer, the receive MTU.

import (
	"net/netip"
	"os"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// rawUDPBatchEnv sets the batch size: a number from 2 to maxRawUDPBatch turns
// batching on. Unset, or any other value, keeps one recvmsg per datagram.
const rawUDPBatchEnv = "MEDIA_RECV_BATCH"

const maxRawUDPBatch = 64

var rawUDPBatchSize = func() int { //nolint:gochecknoglobals
	n, err := strconv.Atoi(os.Getenv(rawUDPBatchEnv))
	if err != nil || n < 2 {
		return 1
	}

	return min(n, maxRawUDPBatch)
}()

// mmsghdr is struct mmsghdr on amd64 and arm64.
type mmsghdr struct {
	hdr syscall.Msghdr
	len uint32
	_   [4]byte
}

// rawUDPBatch is the recvmmsg state of one reader, kept for the life of the
// reader (a candidate has a single read loop).
type rawUDPBatch struct {
	size     int
	payloads [][]byte
	controls [][]byte
	names    []syscall.RawSockaddrAny
	vectors  []syscall.Iovec
	headers  []mmsghdr

	queued int // datagrams the last recvmmsg returned
	dirty  int // headers the kernel has written since they were reset
	next   int // the next of them to hand out
	errno  syscall.Errno
	call   func(fd uintptr) bool
}

func newRawUDPBatch(size, payloadLen, controlLen int) *rawUDPBatch {
	batch := &rawUDPBatch{
		size:     size,
		payloads: make([][]byte, size),
		controls: make([][]byte, size),
		names:    make([]syscall.RawSockaddrAny, size),
		vectors:  make([]syscall.Iovec, size),
		headers:  make([]mmsghdr, size),
	}
	payloads := make([]byte, size*payloadLen)
	controls := make([]byte, size*controlLen)
	for i := range size {
		batch.payloads[i] = payloads[i*payloadLen : (i+1)*payloadLen : (i+1)*payloadLen]
		batch.controls[i] = controls[i*controlLen : (i+1)*controlLen : (i+1)*controlLen]
	}
	for i := range size {
		batch.vectors[i].Base = unsafe.SliceData(batch.payloads[i])
		batch.vectors[i].SetLen(len(batch.payloads[i]))
		batch.headers[i].hdr = syscall.Msghdr{
			Name: (*byte)(unsafe.Pointer(&batch.names[i])), Iov: &batch.vectors[i], Iovlen: 1,
		}
		if controlLen > 0 {
			batch.headers[i].hdr.Control = unsafe.SliceData(batch.controls[i])
		}
	}
	batch.dirty = size
	batch.call = batch.run

	return batch
}

func (b *rawUDPBatch) run(fd uintptr) bool {
	// The kernel writes the name and control lengths and the flags of each
	// header it fills; only those are put back, and only for the headers the
	// last call filled (all of them before the first call).
	for i := range b.dirty {
		b.headers[i].hdr.Namelen = syscall.SizeofSockaddrAny
		b.headers[i].hdr.SetControllen(len(b.controls[i]))
		b.headers[i].hdr.Flags = 0
	}
	b.dirty = 0
	for {
		n, _, errno := syscall.RawSyscall6(unix.SYS_RECVMMSG, fd,
			uintptr(unsafe.Pointer(unsafe.SliceData(b.headers))), uintptr(b.size), 0, 0, 0)
		switch errno {
		case 0:
			b.queued, b.next, b.errno = int(n), 0, 0 //nolint:gosec // at most the batch size
			b.dirty = b.queued

			return true
		case syscall.EINTR:
			continue
		case syscall.EAGAIN:
			b.dirty = 1 // nothing was received; reset the first header anyway

			return false
		default:
			b.queued, b.next, b.errno = 0, 0, errno
			b.dirty = 1

			return true
		}
	}
}

// take hands out the next queued datagram in payload and control, with the
// results of recvmsg for it.
func (b *rawUDPBatch) take(payload, control []byte) (int, int, int, netip.AddrPort) {
	i := b.next
	b.next++
	header := &b.headers[i]
	length := int(header.len)
	flags := int(header.hdr.Flags)
	n := copy(payload, b.payloads[i][:length])
	if n < length {
		flags |= syscall.MSG_TRUNC
	}
	controlLen := int(header.hdr.Controllen) //nolint:gosec // at most the control buffer's length
	oobn := copy(control, b.controls[i][:controlLen])
	if oobn < controlLen {
		flags |= syscall.MSG_CTRUNC
	}

	return n, oobn, flags, sockaddrToAddrPort(&b.names[i])
}

// readBatched is read with batching: a queued datagram is handed out at once,
// and an empty queue is refilled by one recvmmsg.
func (r *rawUDPReceive) readBatched(payload, control []byte) (int, int, int, netip.AddrPort, error) {
	batch := r.batch
	if batch.next >= batch.queued {
		if err := r.raw.Read(batch.call); err != nil {
			// The socket is closed or its read deadline passed.
			return 0, 0, 0, netip.AddrPort{}, err
		}
		if batch.errno != 0 {
			return 0, 0, 0, netip.AddrPort{}, r.recvError("recvmmsg", batch.errno)
		}
	}
	n, oobn, flags, from := batch.take(payload, control)

	return n, oobn, flags, from, nil
}
