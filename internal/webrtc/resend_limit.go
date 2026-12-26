package webrtc

import (
	"sync/atomic"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// nackResponderSize is how many of a stream's packets the NACK responder
// keeps to resend.
const nackResponderSize = 1024

// resendBudgetMax is the most resends a stream can have saved up, and what it
// starts with. It is the size of the NACK responder's buffer: a receiver
// coming out of an outage can ask for all the responder still holds, once.
const resendBudgetMax = nackResponderSize

// While the participant's download is overloaded (SetDownlinkOverloaded),
// a stream earns one resend for every overloadedResendEarnEvery packets it
// sends and holds no more than overloadedResendBudgetMax, and what it saved
// up beyond that is given up. Measured on a 150 kbit download in the
// lone-viewer-overload-lowers-sender scenario, the full budget poured into
// the queue once it began to lose: for about 8 s the link was offered about
// five times what it carries, 75-95 % of what arrived was resends, and once
// that drained resends still took about half the link, while packets queued
// for 500 ms and more are mostly too late to play when their resends come.
// A download that only loses at random, the case NACK repair is for, shows
// no standing queue and is never marked overloaded.
const (
	overloadedResendEarnEvery = 4
	overloadedResendBudgetMax = 32
)

// resendLimiter bounds the resends a receiver can draw from the NACK
// responder. The responder answers every request with whatever its buffer
// still holds, as often as it is asked. One RTCP datagram of 1400 bytes names
// 5848 packets, and a participant that sent 49 of them in five seconds, all
// for the newest packets of a stream it was receiving, drew 352 MB from the
// server: about 537 Mbit/s out for about 14 KB/s in, with one core spent on
// encrypting them. The limit on what a participant is sent (the router's) does
// not see resends.
//
// Each packet of a stream that goes out earns the stream one resend, up to
// resendBudgetMax, and each resend spends one; a resend with nothing left to
// spend is not sent. A receiver cannot need more than that: one that loses
// half of everything, resends included, asks for as many packets again as it
// was sent. What a receiver can draw is then at most what it is sent anyway,
// once more, plus one buffer.
//
// The limiter sits where the responder writes, between it and the header
// cloner, so it sees every packet of the stream on its way out and nothing of
// the requests: those reach the responder, and the router's relay to the
// publisher, as before. A refused resend is dropped, never held: the receiver
// asks again, as it does for a resend lost on the way.
type resendLimiter struct {
	interceptor.NoOp
	// refused counts the resends not sent, over all streams of the peer.
	refused atomic.Int64
	// overloaded is set while the SFU measures the participant's download
	// as overloaded (media.Router.RefreshResendLimits).
	overloaded atomic.Bool
}

// NewInterceptor makes the limiter its own factory. A registry is built for
// one peer connection, so the limiter and its count are that peer's.
func (l *resendLimiter) NewInterceptor(string) (interceptor.Interceptor, error) {
	return l, nil
}

// BindLocalStream gives a stream that answers NACKs its budget.
func (l *resendLimiter) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	if !streamAnswersNacks(info) {
		return writer
	}
	stream := &resendBudget{}
	stream.left.Store(resendBudgetMax)
	ssrc, separate := info.SSRC, info.SSRCRetransmission != 0 && info.PayloadTypeRetransmission != 0
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		var resend bool
		if separate {
			// The responder resends on the RTX stream and nothing else is
			// sent there.
			resend = header.SSRC != ssrc
		} else {
			resend = stream.behindNewest(header.SequenceNumber)
		}
		overloaded := l.overloaded.Load()
		if !resend {
			stream.earn(overloaded)
			return writer.Write(header, payload, attributes)
		}
		// A copy sent unasked is at most one a packet and has a bound of its
		// own (early_resend.go); the budget is for what a receiver asks for.
		if early, ok := attributes[earlyResendKey{}].(*bool); ok && *early {
			return writer.Write(header, payload, attributes)
		}
		if !stream.spend(overloaded) {
			l.refused.Add(1)
			// The responder's resends say so, to let the packet be asked
			// for again at once (nack_responder.go).
			if refused, ok := attributes[resendRefusalKey{}].(*bool); ok {
				*refused = true
			}
			return 0, nil
		}
		return writer.Write(header, payload, attributes)
	})
}

// streamAnswersNacks reports whether the NACK responder serves the stream:
// those that negotiated plain NACK feedback, which audio does not.
func streamAnswersNacks(info *interceptor.StreamInfo) bool {
	for _, feedback := range info.RTCPFeedback {
		if feedback.Type == "nack" && feedback.Parameter == "" {
			return true
		}
	}
	return false
}

// resendBudget is one stream's count of resends it may still send. The
// stream's packets are written by one goroutine and the responder's resends
// by one goroutine per request, so everything here is atomic.
type resendBudget struct {
	left atomic.Int32
	// newest is the newest sequence number sent, with bit 16 set once there
	// is one. Only a stream without an RTX stream reads it: there a resend
	// goes out with the number of the packet it repeats, and is known by not
	// being newer than what was sent before it. A late packet the router
	// passes on reads as a resend too, and spends one like it.
	newest atomic.Uint32
	// sent counts the stream's packets while the download is overloaded, so
	// that only every overloadedResendEarnEvery-th earns a resend.
	sent atomic.Uint32
}

func (b *resendBudget) earn(overloaded bool) {
	limit := int32(resendBudgetMax)
	if overloaded {
		if b.sent.Add(1)%overloadedResendEarnEvery != 0 {
			return
		}
		limit = overloadedResendBudgetMax
	}
	for {
		left := b.left.Load()
		if left >= limit || b.left.CompareAndSwap(left, left+1) {
			return
		}
	}
}

func (b *resendBudget) spend(overloaded bool) bool {
	for {
		left := b.left.Load()
		if overloaded && left > overloadedResendBudgetMax {
			// What was saved up on a download with room is given up.
			b.left.CompareAndSwap(left, overloadedResendBudgetMax)
			continue
		}
		if left <= 0 {
			return false
		}
		if b.left.CompareAndSwap(left, left-1) {
			return true
		}
	}
}

// behindNewest reports whether sequence is not newer than the newest number
// sent on the stream, and records it as the newest when it is.
func (b *resendBudget) behindNewest(sequence uint16) bool {
	for {
		newest := b.newest.Load()
		if newest&(1<<16) != 0 && int16(sequence-uint16(newest)) <= 0 {
			return true
		}
		if b.newest.CompareAndSwap(newest, 1<<16|uint32(sequence)) {
			return false
		}
	}
}
