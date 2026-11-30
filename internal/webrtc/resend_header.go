package webrtc

import (
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// resendHeaderCloner gives the NACK responder's resends a header of their
// own. The responder serves each NACK in its own goroutine and hands on the
// header it stored, so two NACKs for one packet would have the transport-cc
// stamper write to one header at once. It sits between the responder and the
// stamper, and copies only what can be a resend: with an RTX stream those are
// the packets on its SSRC; without one a resend cannot be told from the
// packet it repeats, so every packet is copied.
type resendHeaderCloner struct {
	interceptor.NoOp
}

// NewInterceptor makes the cloner its own factory; it keeps no state.
func (c resendHeaderCloner) NewInterceptor(string) (interceptor.Interceptor, error) {
	return &c, nil
}

// BindLocalStream copies the header of each packet that may be a resend.
// Streams that negotiated no NACK have none.
func (c *resendHeaderCloner) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	resends := false
	for _, feedback := range info.RTCPFeedback {
		if feedback.Type == "nack" && feedback.Parameter == "" {
			resends = true
		}
	}
	if !resends {
		return writer
	}
	ssrc, separate := info.SSRC, info.SSRCRetransmission != 0 && info.PayloadTypeRetransmission != 0
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if separate && header.SSRC == ssrc {
			return writer.Write(header, payload, attributes)
		}
		// The writers below marshal the header before Write returns and keep
		// no reference to it, so the copy goes back to the pool after that.
		pooled := pooledHeaders.Get().(*pooledHeader)
		copied, ok := pooled.copyOf(header)
		if !ok {
			pooledHeaders.Put(pooled)
			clone := header.Clone()
			return writer.Write(&clone, payload, attributes)
		}
		n, err := writer.Write(copied, payload, attributes)
		pooledHeaders.Put(pooled)
		return n, err
	})
}

const (
	// pooledExtensions is the most header extensions a pooled copy holds. Its
	// extension array has one spare slot, so the transport-cc stamper's
	// SetExtension appends without growing the slice.
	pooledExtensions = 8
	// pooledHeaderBytes holds the marshalled header a copy is made through:
	// the fixed part, up to fifteen CSRCs and the extensions above.
	pooledHeaderBytes = 512
)

// pooledHeader is a reusable copy of an rtp.Header. rtp.Header.Clone allocates
// a slice for the CSRCs, one for the extensions and one per extension payload.
// Here the header is marshalled into wire and parsed back: the extension
// payloads point into wire, and the arrays the struct already holds take the
// CSRCs and extensions.
type pooledHeader struct {
	header     rtp.Header
	extensions [pooledExtensions + 1]rtp.Extension
	csrc       [15]uint32
	wire       [pooledHeaderBytes]byte
}

var pooledHeaders = sync.Pool{New: func() any { return new(pooledHeader) }}

// copyOf makes p hold a copy of src and returns it. It reports false, leaving
// the copy unused, when src does not fit: too many extensions, or a header
// that does not marshal into wire.
func (p *pooledHeader) copyOf(src *rtp.Header) (*rtp.Header, bool) {
	size := src.MarshalSize()
	if size > len(p.wire) || len(src.Extensions) > pooledExtensions {
		return nil, false
	}
	n, err := src.MarshalTo(p.wire[:size])
	if err != nil {
		return nil, false
	}
	p.header = rtp.Header{CSRC: p.csrc[:0], Extensions: p.extensions[:0]}
	if _, err := p.header.Unmarshal(p.wire[:n]); err != nil {
		return nil, false
	}
	// Unmarshal does not carry these over: the profile is on the wire only
	// when the extension bit is set, and the other two are not in the header.
	p.header.ExtensionProfile = src.ExtensionProfile
	p.header.PaddingSize = src.PaddingSize
	p.header.PayloadOffset = src.PayloadOffset
	return &p.header, true
}
