package media

import (
	"time"

	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/webrtc"
)

// egressHeaderExtensions gives one receiver's forwarded packets the header
// extensions that receiver's connection expects. A publisher's packet
// arrives with its own connection's extensions: its transceiver's mid, its
// simulcast rid, its transport-wide sequence. Forwarded unchanged they named
// the publisher's mid ("4", "5") to a receiver whose transceiver for that
// track had another (1, 6, 8, ...); Chrome routes an incoming packet by its
// mid before its SSRC, so a forwarded camera layer was delivered to
// whichever of the receiver's transceivers happened to have that mid, and
// the sender's top layer decoded at 0 px (B17 in docs/network-testing.md).
// Their IDs are the publisher's too, which a receiver reads with its own
// map (a Firefox publisher numbers them differently). So every publisher
// extension is dropped, the receiver's own transceiver mid is set, and the
// transport-cc header extension interceptor adds the SFU's transport-wide
// sequence.
//
// A target's packets are written by its single writer goroutine, the only
// user of this value.
type egressHeaderExtensions struct {
	peer   *webrtc.Peer
	sender *pion.RTPSender

	// transceiver is the receiver transceiver that owns sender, found once
	// when the target is created. Its mid is read per packet until it
	// appears: RTPTransceiver.Mid is an atomic.Value load (pion/webrtc
	// v4.2.30 rtptransceiver.go:286), whereas finding the transceiver means
	// GetTransceivers, which takes the receiver connection's exclusive pc.mu
	// (peerconnection.go:2572). A new sender has no mid until the receiver's
	// next CreateOffer assigns one (peerconnection.go:760-776), and that offer
	// waits behind any offer in flight; until then every packet to every new
	// target of that receiver used to take pc.mu and walk all its
	// transceivers, up to ~200 writers contending with the CreateOffer that
	// holds pc.mu for its whole SDP build (peerconnection.go:727-728).
	transceiver *pion.RTPTransceiver
	// lastLookup throttles the GetTransceivers fallback for a sender whose
	// transceiver was not found at creation (removed concurrently).
	lastLookup time.Time

	resolved bool
	midID    uint8
	mid      []byte

	// out and ext are reused for every packet this target writes: only the
	// target's single writer goroutine calls packet(), and WriteRTP copies the
	// packet before returning (see the enqueue note in router.go). ext has
	// room for two extensions: the mid, plus the one the TWCC stamper appends
	// after packet() returns. That append writes into ext[1] instead of
	// allocating, which is safe for the same reason out is reused. packet()
	// resets the length to 1 on every call.
	out rtp.Packet
	ext [2]rtp.Extension
}

func newEgressHeaderExtensions(peer *webrtc.Peer, sender *pion.RTPSender) *egressHeaderExtensions {
	e := newEgressHeaderExtensionsOn(peer, sender, nil)
	if e == nil {
		return nil
	}
	// The caller runs right after AddTrack returned this sender, so its
	// transceiver is already attached: AddTrack sets it under pc.mu before
	// returning (peerconnection.go:2582-2614). It stays there until
	// RemoveTrack (rtptransceiver.go:414-416), after which the target is
	// stopped.
	e.lookupTransceiver()
	return e
}

// newEgressHeaderExtensionsOn is newEgressHeaderExtensions for a sender whose
// transceiver is already known, and takes no lock. A publication swap uses it
// under r.mu: ReplaceTrack keeps the sender on the transceiver it had
// (rtpsender.go ReplaceTrack never touches it), so the old target's
// transceiver is still the sender's. A nil transceiver is looked up by
// resolve, on the writer goroutine.
func newEgressHeaderExtensionsOn(peer *webrtc.Peer, sender *pion.RTPSender, transceiver *pion.RTPTransceiver) *egressHeaderExtensions {
	if peer == nil || sender == nil {
		return nil
	}
	return &egressHeaderExtensions{peer: peer, sender: sender, transceiver: transceiver}
}

// lookupTransceiver finds the transceiver whose sender is e.sender. It takes
// the receiver connection's pc.mu, so it runs once at creation and, only if
// that missed, at most once per egressTransceiverRetry from resolve.
func (e *egressHeaderExtensions) lookupTransceiver() {
	connection := e.peer.Connection()
	if connection == nil {
		return
	}
	for _, transceiver := range connection.GetTransceivers() {
		if transceiver.Sender() == e.sender {
			e.transceiver = transceiver
			return
		}
	}
}

// egressTransceiverRetry bounds how often a target whose transceiver was not
// found at creation looks for it again on the per-packet path.
const egressTransceiverRetry = 50 * time.Millisecond

// resolve finds the receiver transceiver's mid and the mid extension's ID on
// the receiver's connection, once both are negotiated. Before then it costs
// two atomic loads per packet and takes no lock.
func (e *egressHeaderExtensions) resolve() {
	if e == nil || e.resolved {
		return
	}
	if e.transceiver == nil {
		now := time.Now()
		if now.Sub(e.lastLookup) < egressTransceiverRetry {
			return
		}
		e.lastLookup = now
		e.lookupTransceiver()
		if e.transceiver == nil {
			return
		}
	}
	// The sender check keeps the old scan's meaning: a sender that RemoveTrack
	// took off this transceiver (which a later AddTrack may reuse) never
	// resolves to that transceiver's mid. Sender is an atomic load too
	// (rtptransceiver.go:239).
	if e.transceiver.Sender() != e.sender {
		return
	}
	mid := e.transceiver.Mid()
	if mid == "" {
		return
	}
	for _, extension := range e.sender.GetParameters().HeaderExtensions {
		if extension.URI == sdp.SDESMidURI {
			e.midID = uint8(extension.ID)
		}
	}
	e.mid = []byte(mid)
	e.resolved = true
}

// packet returns what this receiver is sent for packet: a copy without the
// publisher's header extensions and with the receiver's own mid when its
// connection negotiated the mid extension. packet itself, shared with every
// other receiver's writer, is not modified. On a resolved receiver the copy
// is e.out, reused by the next call, and its extension array is e.ext, so
// the result is only valid until the next packet() call on this receiver.
// A nil receiver returns a fresh copy.
func (e *egressHeaderExtensions) packet(packet *rtp.Packet) *rtp.Packet {
	e.resolve()
	setMid := e != nil && e.resolved && e.midID != 0
	if !setMid && !packet.Header.Extension && len(packet.Header.Extensions) == 0 {
		return packet
	}
	if e == nil {
		out := *packet
		out.Header.Extension = false
		out.Header.ExtensionProfile = 0
		out.Header.Extensions = nil
		return &out
	}
	e.out = *packet
	e.out.Header.Extension = false
	e.out.Header.ExtensionProfile = 0
	e.out.Header.Extensions = nil
	if setMid {
		// One-byte extensions carry up to 16 bytes; a longer mid would need
		// the two-byte form, and pion's mids are short decimal strings.
		e.out.Header.Extensions = e.ext[:0:2]
		_ = e.out.Header.SetExtension(e.midID, e.mid)
	}
	return &e.out
}
