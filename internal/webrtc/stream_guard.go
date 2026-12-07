package webrtc

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/pion/transport/v5/packetio"
)

// The library keeps state for every stream id a participant sends on, and
// for every stream id its RTCP names, whether or not the call negotiated it:
// a read stream with its own buffer, kept until the peer connection is
// gone. A participant with its own client can send each packet on a new id.
// Measured between pion peers on one machine (undeclared_ssrc_test.go),
// 2000 RTP packets of 20 bytes on new ids kept 8.2 MB, 4 KB an id; with an
// offer whose one media section names no ids, pion also adds a transceiver
// for every id and the application reads each as a new track, 15 KB and a
// goroutine an id; 3100 ids named in 100 receiver reports kept 8.5 MB, 2.7
// KB an id. Nothing reads a stream nobody negotiated, so its buffer fills to
// the library's limit of 1 MB (RTP) or 100 KB (RTCP): 11 MB sent on 50 new
// ids kept 13.7 MB. All of it came back only once the closed peer was
// dropped. The library offers one place that sees every such stream: the
// buffer factory it asks for each new read stream. The guard below is that
// factory.

// maxRTPReadStreams is how many RTP read streams one peer may hold at once.
// A browser receives on one per stream it sends: audio, three camera layers
// and a screen, each video one with its retransmission stream, about a dozen,
// and the library closes a stream when its receiver stops, so changing codec
// or republishing does not add up. 256 is twenty times that; at 15 KB an id
// on the worst path it is 4 MB.
const maxRTPReadStreams = 256

// maxRTCPReadStreams is how many RTCP read streams one peer may hold at
// once. Besides one per stream the participant sends, the library opens one
// for every stream the server sends it: in a full room of 100 that is about
// three for each of 99 others. A stream removed from a participant can come
// back for a moment as RTCP on its old id, which the library keeps for good,
// so a long meeting adds some. 2048 is about seven times the full room; at
// 2.7 KB an id it is 6 MB.
const maxRTCPReadStreams = 2048

// maxBufferedBytes is what one peer's read streams may hold together. A
// stream the application reads holds almost nothing; the ones nobody reads
// (the RTCP of the participant's own streams, which the router does not
// read, at most 100 KB each, and every stream nobody negotiated) hold what
// was sent until their limit. 16 MB is ten times a dozen full RTCP buffers.
// A packet over it is dropped, as one over a single stream's own limit
// always was; that only touches the participant who sent it.
const maxBufferedBytes = 16 << 20

// The library's own limits for one stream's buffer (srtp/v3 stream_srtp.go
// srtpBufferSize and stream_srtcp.go srtcpBufferSize), kept so a stream the
// application reads behaves exactly as without the guard.
const (
	rtpBufferLimit  = 1000 * 1000
	rtcpBufferLimit = 100 * 1000
)

// streamGuard is one peer's buffer factory. It counts the peer's open read
// streams of each kind and the bytes they hold, refuses bytes over the
// budget, and reports once when a count goes over its limit so the peer can
// be closed: an id's state other than its buffer cannot be refused, only
// ended with the connection.
type streamGuard struct {
	maxRTP, maxRTCP int64
	maxBytes        int64

	rtp, rtcp         atomic.Int64
	peakRTP, peakRTCP atomic.Int64
	buffered          atomic.Int64
	exceeded          atomic.Bool
	onExceeded        func(kind string, streams int64)
}

func newStreamGuard() *streamGuard {
	return &streamGuard{maxRTP: maxRTPReadStreams, maxRTCP: maxRTCPReadStreams, maxBytes: maxBufferedBytes}
}

// newBuffer is the SettingEngine's BufferFactory. The library calls it with
// its session lock held, from the goroutine that reads every packet, so the
// report runs on its own goroutine.
func (g *streamGuard) newBuffer(packetType packetio.BufferPacketType, _ uint32) io.ReadWriteCloser {
	live, peak, limit, kind, size := &g.rtp, &g.peakRTP, g.maxRTP, "rtp", rtpBufferLimit
	if packetType == packetio.RTCPBufferPacket {
		live, peak, limit, kind, size = &g.rtcp, &g.peakRTCP, g.maxRTCP, "rtcp", rtcpBufferLimit
	}
	buffer := &guardedBuffer{Buffer: packetio.NewBuffer(), guard: g, live: live}
	buffer.SetLimitSize(size)
	count := live.Add(1)
	if count > limit {
		// The stream is refused: its buffer is closed from the start, so
		// writes fail and it holds nothing.
		_ = buffer.Close()
		if g.exceeded.CompareAndSwap(false, true) && g.onExceeded != nil {
			go g.onExceeded(kind, count)
		}
		return buffer
	}
	for {
		previous := peak.Load()
		if count <= previous || peak.CompareAndSwap(previous, count) {
			break
		}
	}
	return buffer
}

// guardedBuffer is the library's packet buffer with the bytes it holds
// counted against the peer's budget.
type guardedBuffer struct {
	*packetio.Buffer
	guard *streamGuard
	live  *atomic.Int64

	mu       sync.Mutex
	recorded int64
	closed   bool
}

func (b *guardedBuffer) Write(packet []byte) (int, error) {
	return b.WriteWithAttributes(packet, nil)
}

func (b *guardedBuffer) WriteWithAttributes(packet []byte, attributes packetio.Attributes) (int, error) {
	if b.guard.buffered.Load()+int64(len(packet)) > b.guard.maxBytes {
		return 0, packetio.ErrFull
	}
	n, err := b.Buffer.Write(packet, attributes)
	b.account()
	return n, err
}

func (b *guardedBuffer) Read(packet []byte) (int, error) {
	n, _, err := b.ReadWithAttributes(packet, nil)
	return n, err
}

func (b *guardedBuffer) ReadWithAttributes(packet []byte, attributes packetio.Attributes) (int, packetio.Attributes, error) {
	n, attributes, err := b.Buffer.Read(packet, attributes)
	b.account()
	return n, attributes, err
}

func (b *guardedBuffer) Close() error {
	err := b.Buffer.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.closed = true
		b.live.Add(-1)
		b.guard.buffered.Add(-b.recorded)
		b.recorded = 0
	}
	return err
}

// account brings the peer's total up to date with what this buffer holds
// now. A write and a read can finish together; each takes the size at the
// moment it holds the lock, so the total is right after the later of them.
func (b *guardedBuffer) account() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	size := int64(b.Buffer.Size())
	b.guard.buffered.Add(size - b.recorded)
	b.recorded = size
}
