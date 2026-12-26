package media

import (
	"log/slog"

	"SlowMeet/internal/webrtc"
)

// A receiver's download counts as overloaded on the same bars the browser
// sheds remote cameras on (incomingOverload in web/js/adaptation-policy.js):
// a queue that does not empty above viewerOverloadQueueMs, or loss above
// viewerOverloadLoss10 alongside a queue above viewerOverloadLossQueueMs.
// Loss alone is not overload: a cellular link loses packets NACK repairs
// without being full, and lowering a sender for that blurs video that plays.
const (
	viewerOverloadQueueMs     = 300
	viewerOverloadLossQueueMs = 150
	viewerOverloadLoss10      = 50
)

// SourcesWithViewersOverloaded returns the publishers whose video every one
// of its receivers takes on an overloaded download, as the SFU measures each
// download (webrtc.Peer.DownlinkQueueDelay and DownlinkQuality). A publisher
// in it can lower what it sends without costing any viewer anything: in a
// two-person call the one viewer otherwise sheds the only remote camera. A
// publisher with one viewer on a good download is left alone, and so is a
// receiver without a measurement, which counts as not overloaded; the
// receiver then sheds cameras itself (chooseIncomingCameraShed).
//
// The video is the camera sent without simulcast and the screen share. A
// simulcast camera is left out: the receivers already pick a lower layer.
// Only receivers subscribed to a camera count: one that shed the camera no
// longer takes it. Returns nil, without allocating, when no receiver is
// overloaded, which is the common case; called once per hub tick.
func (r *Router) SourcesWithViewersOverloaded() map[string]bool {
	overloaded := r.downlinkOverloaded
	if overloaded == nil {
		overloaded = peerDownlinkOverloaded
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	found := false
	for _, pub := range r.pubs {
		if !viewerOverloadVideo(pub) {
			continue
		}
		for receiverID := range pub.tracks {
			if over, ok := overloaded(r.peers[receiverID]); ok && over && r.shouldSubscribeLocked(pub, receiverID) {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return nil
	}
	verdict := make(map[string]bool)
	for _, pub := range r.pubs {
		if !viewerOverloadVideo(pub) {
			continue
		}
		for receiverID := range pub.tracks {
			if !r.shouldSubscribeLocked(pub, receiverID) {
				continue
			}
			over, ok := overloaded(r.peers[receiverID])
			all, seen := verdict[pub.sourceID]
			verdict[pub.sourceID] = ok && over && (!seen || all)
		}
	}
	for sourceID, all := range verdict {
		if !all {
			delete(verdict, sourceID)
		}
	}
	return verdict
}

// SourcesWithListenersOverloaded returns the publishers of a microphone that
// at least one receiver takes on an overloaded download. One is enough here,
// unlike for video: a listener cannot shed a voice, and a lower voice bitrate
// costs the others almost nothing. Returns nil, without allocating, when no
// receiver is overloaded; called once per hub tick.
func (r *Router) SourcesWithListenersOverloaded() map[string]bool {
	overloaded := r.downlinkOverloaded
	if overloaded == nil {
		overloaded = peerDownlinkOverloaded
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var verdict map[string]bool
	for _, pub := range r.pubs {
		if pub.role != SourceRoleAudio {
			continue
		}
		for receiverID := range pub.tracks {
			if over, ok := overloaded(r.peers[receiverID]); ok && over {
				if verdict == nil {
					verdict = make(map[string]bool)
				}
				verdict[pub.sourceID] = true
				break
			}
		}
	}
	return verdict
}

func viewerOverloadVideo(pub *publication) bool {
	return pub.role == SourceRoleScreen || (pub.role == SourceRoleCamera && pub.layer == "")
}

func peerDownlinkOverloaded(peer *webrtc.Peer) (overloaded, ok bool) {
	loss10, _, _, ok := peer.DownlinkQuality()
	if !ok {
		return false, false
	}
	queueMs, ok := peer.DownlinkQueueDelay()
	if !ok {
		return false, false
	}
	return queueMs > viewerOverloadQueueMs || (loss10 > viewerOverloadLoss10 && queueMs > viewerOverloadLossQueueMs), true
}

// RefreshResendLimits tells each participant's peer whether its download is
// overloaded, on the same bars as SourcesWithViewersOverloaded; while it is,
// the participant can draw far fewer resends (webrtc resend_limit.go), so
// resends of packets already queued too long to play stop filling the
// queue. A peer without a measurement counts as not overloaded. It runs on
// every hub source quality tick: two atomic reads a peer.
func (r *Router) RefreshResendLimits() {
	overloaded := r.downlinkOverloaded
	if overloaded == nil {
		overloaded = peerDownlinkOverloaded
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for participantID, peer := range r.peers {
		over, ok := overloaded(peer)
		if peer.SetDownlinkOverloaded(ok && over) {
			slog.Default().Info("resend_limit_overloaded", "participant_id", participantID, "overloaded", ok && over)
		}
	}
}
