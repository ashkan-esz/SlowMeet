package webrtc

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// transportStamper writes the transport-wide sequence numbers of one peer's
// outgoing packets, as pion's twcc.HeaderExtensionInterceptor does, with one
// difference: on a stream that answers NACKs without an RTX stream, a packet
// that repeats a sequence number already sent goes out with the transport
// number it was sent with the first time, and one too far behind for that
// number to be known for certain is not sent at all (sentTransportNumbers).
//
// Such a packet is the NACK responder's resend, which has to keep the lost
// packet's sequence number and so gets its SRTP index: it is encrypted with
// the same nonce. Under AEAD_AES_128_GCM the RTP header is the authenticated
// data, so a fresh transport number made it a second, different message under
// one nonce, which gives away the session's authentication key to anyone who
// sees both. With the first number it is the same bytes again, which reveal
// nothing. The cost is that the receiver reports that number as arrived and
// the downlink meter does not see the loss the resend repaired. Streams with
// RTX, which every browser negotiates, keep that measurement: each resend
// there has a sequence number of its own on the RTX SSRC (resendHeaderCloner)
// and so a transport number of its own.
type transportStamper struct {
	interceptor.NoOp
	next atomic.Uint32
}

// transportStamperFactory builds one stamper, and so one transport-wide
// counter, for each peer connection's registry.
type transportStamperFactory struct{}

func (transportStamperFactory) NewInterceptor(string) (interceptor.Interceptor, error) {
	return &transportStamper{}, nil
}

var errNilHeader = errors.New("transport stamper: header is nil")

// BindLocalStream stamps every packet of a stream that negotiated
// transport-cc.
func (s *transportStamper) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	id := transportCCExtensionID(info)
	if id == 0 {
		return writer
	}
	var sent *sentTransportNumbers
	if streamAnswersNacks(info) && (info.SSRCRetransmission == 0 || info.PayloadTypeRetransmission == 0) {
		sent = &sentTransportNumbers{}
	}
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if header == nil {
			return 0, errNilHeader
		}
		var number uint16
		if sent != nil {
			var ok bool
			if number, ok = sent.numberFor(header.SequenceNumber, &s.next); !ok {
				// A resend whose record is gone, or a packet far too late
				// to help. Numbering it afresh could encrypt its SRTP
				// index a second time with another header, so it is not
				// sent, as the limiter drops a refused resend; the
				// receiver asks again.
				return 0, nil
			}
		} else {
			number = uint16(s.next.Add(1) - 1)
		}
		tcc, err := (&rtp.TransportCCExtension{TransportSequence: number}).Marshal()
		if err != nil {
			return 0, err
		}
		if err := header.SetExtension(id, tcc); err != nil {
			return 0, err
		}
		return writer.Write(header, payload, attributes)
	})
}

// sentTransportNumbers remembers the transport number each of a stream's
// recent sequence numbers went out with.
//
// It must know every packet the NACK responder can still resend, and it
// cannot ask the responder: pion's resendPackets takes the packet from its
// buffer under the buffer's lock and writes it after letting go, so the
// stream's own goroutine can store and send more packets before the resend
// gets here. With only as many slots as the responder holds, a resend of the
// oldest packet it holds could find its slot taken by the packet one buffer
// newer and go out with a fresh transport number. So the ring holds two
// buffers, and what it cannot vouch for is not sent: a sequence number at
// least the ring behind the newest one stamped, and not in its slot, may have
// gone out with a number since overwritten, so it is dropped rather than
// numbered again. That costs a resend only if the stream sent a whole buffer
// more while it waited; the receiver asks again.
//
// Anything nearer is certain. A slot is written only for a sequence number
// newer than the newest or less than the ring behind it, so it never goes
// back to an older one: a sequence number that went out less than the ring
// behind the newest is still in its slot, and one that is not there never
// went out. "Behind" is up to half the sequence space, exactly half
// included, as the SRTP sender judges its rollover counter: one further
// behind than that is the next cycle's there too, with another SRTP index
// and so another nonce. (Exactly half it may judge either way; dropping is
// safe for both.)
type sentTransportNumbers struct {
	// mu makes looking a sequence number up and numbering it one step. A
	// resend runs in the responder's goroutine for its NACK and can come
	// before the packet it repeats has passed here.
	mu      sync.Mutex
	started bool
	newest  uint16
	slots   [2 * nackResponderSize]sentTransportNumber
}

type sentTransportNumber struct {
	used     bool
	sequence uint16
	number   uint16
}

// numberFor returns the transport number sequence went out with, or takes the
// next one from next and records it. It reports false, taking no number, for
// a sequence number it cannot be sure never went out.
func (n *sentTransportNumbers) numberFor(sequence uint16, next *atomic.Uint32) (uint16, bool) {
	slot := &n.slots[int(sequence)%len(n.slots)]
	n.mu.Lock()
	defer n.mu.Unlock()
	if slot.used && slot.sequence == sequence {
		return slot.number, true
	}
	if behind := n.newest - sequence; n.started && behind <= 1<<15 {
		if int(behind) >= len(n.slots) {
			return 0, false
		}
	} else {
		n.started, n.newest = true, sequence
	}
	*slot = sentTransportNumber{used: true, sequence: sequence, number: uint16(next.Add(1) - 1)}
	return slot.number, true
}
