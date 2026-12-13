package media

import (
	"sync"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// egressTrack is the local track one publication is forwarded on to one
// receiver. It is pion's TrackLocalStaticRTP, which still matches the codec in
// Bind and answers ID, Kind and the rest, with its own write path for the one
// binding such a track has.
//
// Since pion/webrtc v4.2.30, TrackLocalStaticRTP.WriteRTP gives every binding
// a deep copy of the header (rtp.Header.Clone in track_local_static.go
// writeRTP), so that one sender's interceptors cannot leak header extensions
// into the next binding. That is three allocations, about 100 bytes, per
// forwarded packet per receiver: the extension slice, the mid's payload, and
// the slice again when the transport-cc stamper appends to the copy, whose
// capacity is exactly its length. It also undoes egressHeaderExtensions,
// which hands each receiver's writer a header whose extension array is that
// receiver's own and has room for the stamper's extension.
//
// A track the router creates is bound to one sender, so there is no next
// binding to protect. With one binding, WriteRTP here writes the way pion did
// up to v4.2.23: a shallow copy of the packet, with this binding's SSRC and
// payload type, whose extension storage is the caller's. Callers own that
// storage for the duration of the call: the router's writers pass the copy
// egressHeaderExtensions.packet made for this receiver. A packet with no
// extensions may be one shared by every receiver; its empty extension slice
// is dropped so that the stamper's append cannot write into shared capacity.
// With any other number of bindings it is pion's write, clone included.
type egressTrack struct {
	*pion.TrackLocalStaticRTP

	mu       sync.RWMutex
	bindings []egressBinding
}

type egressBinding struct {
	id          string
	ssrc        pion.SSRC
	payloadType pion.PayloadType
	writeStream pion.TrackLocalWriter
}

func newEgressTrack(codec pion.RTPCodecCapability, id, streamID string) (*egressTrack, error) {
	track, err := pion.NewTrackLocalStaticRTP(codec, id, streamID)
	if err != nil {
		return nil, err
	}
	return &egressTrack{TrackLocalStaticRTP: track}, nil
}

// Bind lets pion match the codec, which also records the binding pion's own
// write would use, and keeps what this write path needs.
func (t *egressTrack) Bind(context pion.TrackLocalContext) (pion.RTPCodecParameters, error) {
	codec, err := t.TrackLocalStaticRTP.Bind(context)
	if err != nil {
		return codec, err
	}
	t.mu.Lock()
	t.bindings = append(t.bindings, egressBinding{
		id:          context.ID(),
		ssrc:        context.SSRC(),
		payloadType: codec.PayloadType,
		writeStream: context.WriteStream(),
	})
	t.mu.Unlock()
	return codec, nil
}

// Unbind forgets the binding here and in pion's track. Like pion's, it waits
// for a write in progress.
func (t *egressTrack) Unbind(context pion.TrackLocalContext) error {
	t.mu.Lock()
	for i := range t.bindings {
		if t.bindings[i].id == context.ID() {
			t.bindings = append(t.bindings[:i], t.bindings[i+1:]...)
			break
		}
	}
	t.mu.Unlock()
	return t.TrackLocalStaticRTP.Unbind(context)
}

// egressPackets holds the shallow copies WriteRTP sends, as pion's own packet
// pool did, so that a write allocates nothing of its own.
var egressPackets = sync.Pool{New: func() any { return new(rtp.Packet) }}

// WriteRTP sends p to the track's binding without modifying p.
func (t *egressTrack) WriteRTP(p *rtp.Packet) error {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.bindings) != 1 {
		return t.TrackLocalStaticRTP.WriteRTP(p)
	}
	binding := t.bindings[0]
	packet := egressPackets.Get().(*rtp.Packet)
	*packet = *p
	packet.Header.SSRC = uint32(binding.ssrc)
	packet.Header.PayloadType = uint8(binding.payloadType)
	// The writer takes header and payload apart, so padding has to be in the
	// header (as pion does).
	if packet.PaddingSize != 0 && packet.Header.PaddingSize == 0 {
		packet.Header.PaddingSize = packet.PaddingSize
	}
	if len(packet.Header.Extensions) == 0 {
		packet.Header.Extensions = nil
	}
	_, err := binding.writeStream.WriteRTP(&packet.Header, packet.Payload)
	*packet = rtp.Packet{}
	egressPackets.Put(packet)
	return err
}
