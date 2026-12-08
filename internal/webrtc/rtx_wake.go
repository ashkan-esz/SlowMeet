package webrtc

import (
	"encoding/binary"
	"strings"
	"sync"

	"github.com/pion/interceptor"
	pion "github.com/pion/webrtc/v4"
)

// rtxWake tells the reader of a video track that a retransmission has come.
//
// The library keeps a track's retransmissions apart from its packets. A read
// of the track takes a waiting retransmission only before it starts to wait
// for the next packet of the track itself (webrtc/v4@v4.2.23
// track_remote.go:153-162, rtpreceiver.go:807-833), so a resend that comes
// while the reader waits stays queued until the camera sends its next packet
// or the reader's deadline passes: up to a frame interval, and the router's
// whole 100 ms poll on a quiet screen share. The server's request generator
// hears of a resend only when the router reads it (nack_generator.go
// markArrived), so in that time it may ask the publisher again for a packet
// that is already here. rtxWake runs a waker the router set for the
// retransmission stream as each resend is read off the network, and the
// router's waker cuts the wait short.
//
// It only observes reads; where it sits among the interceptors does not
// matter. One rtxWake serves one peer connection; it is its own factory.
type rtxWake struct {
	interceptor.NoOp

	// wakers holds a *rtxWaker for each retransmission SSRC whose reader
	// wants waking. It is looked up at each read: the library binds a
	// retransmission stream when the remote description is applied or its
	// first packet comes, which may be before or after the router reads the
	// track.
	wakers sync.Map
}

// rtxWaker is one registration. It is a pointer so that a removal can tell
// its own registration from a later one for the same SSRC.
type rtxWaker struct {
	wake func()
}

func newRTXWake() *rtxWake {
	return &rtxWake{}
}

// NewInterceptor makes the waker its own factory.
func (w *rtxWake) NewInterceptor(string) (interceptor.Interceptor, error) {
	return w, nil
}

// BindRemoteStream wraps the reader of each retransmission stream. The
// library binds those with the codec's MIME type replaced by video/rtx and no
// RTCP feedback (webrtc/v4@v4.2.23 rtpreceiver.go:249-255); a stream it
// learns of from its first packet takes the MIME type of that packet's
// payload type (peerconnection.go:2111-2157), which is video/rtx too.
func (w *rtxWake) BindRemoteStream(info *interceptor.StreamInfo, reader interceptor.RTPReader) interceptor.RTPReader {
	if !strings.EqualFold(info.MimeType, pion.MimeTypeRTX) {
		return reader
	}
	ssrc := info.SSRC
	return interceptor.RTPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, attributes, err := reader.Read(buffer, attributes)
		if err == nil && rtxCarriesPacket(buffer[:n]) {
			if waker, ok := w.wakers.Load(ssrc); ok {
				waker.(*rtxWaker).wake()
			}
		}
		return n, attributes, err
	})
}

// set registers wake for the retransmission stream rtxSSRC, replacing what
// was there, and returns what removes it again.
func (w *rtxWake) set(rtxSSRC uint32, wake func()) (remove func()) {
	waker := &rtxWaker{wake: wake}
	w.wakers.Store(rtxSSRC, waker)
	return func() { w.wakers.CompareAndDelete(rtxSSRC, waker) }
}

// rtxCarriesPacket reports whether a packet of a retransmission stream holds
// a resend. A packet whose body after the header and padding is shorter than
// the two bytes of the original sequence number is a bandwidth probe, which
// the library throws away rather than passing to the track's reader
// (webrtc/v4@v4.2.23 rtpreceiver.go:704-731); waking the reader for it would
// only cost a read that finds nothing. The header is measured as the library
// measures it.
func rtxCarriesPacket(packet []byte) bool {
	n := len(packet)
	if n < 12 {
		return false
	}
	headerLength := 12 + 4*int(packet[0]&0b1111)
	if packet[0]&0b10000 != 0 {
		if n < headerLength+4 {
			return false
		}
		headerLength += 4 * (1 + int(binary.BigEndian.Uint16(packet[headerLength+2:headerLength+4])))
	}
	paddingLength := 0
	if packet[0]&0b100000 != 0 {
		paddingLength = int(packet[n-1])
	}
	return n-headerLength-paddingLength >= 2
}
