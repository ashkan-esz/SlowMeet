package media

import (
	"time"

	"SlowMeet/internal/webrtc"
)

// audioLossHintInterval is how often the router recomputes the publishers'
// audio loss hints. The hints reach a browser in its receiver reports, sent
// once a second, and its Opus encoder smooths them over about 10 s, so a
// faster refresh would change nothing it does.
const audioLossHintInterval = time.Second

// RefreshAudioLossHints gives each microphone publisher the worst download
// loss among the receivers of its audio, as the SFU measures it from their
// transport-cc feedback (webrtc.Peer.DownlinkQuality). The publisher's peer
// then reports at least that loss for its microphone, so the browser's Opus
// encoder adds in-band FEC for those listeners (webrtc audio_loss_hint.go).
// A receiver without a measurement counts for nothing; a publication without
// a measured receiver clears its publisher's hint.
//
// It runs on the hub's source quality tick and does its work at most once
// per audioLossHintInterval, so it adds no wake-up of its own.
func (r *Router) RefreshAudioLossHints(now time.Time) {
	last := r.audioLossHintAt.Load()
	if last != 0 && now.Sub(time.Unix(0, last)) < audioLossHintInterval {
		return
	}
	if !r.audioLossHintAt.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	downlinkLoss := r.downlinkLoss
	if downlinkLoss == nil {
		downlinkLoss = peerDownlinkLoss
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.role != SourceRoleAudio || pub.source == nil {
			continue
		}
		worst := 0
		for receiverID := range pub.tracks {
			if loss10, ok := downlinkLoss(r.peers[receiverID]); ok && loss10 > worst {
				worst = loss10
			}
		}
		pub.source.SetAudioLossHint(worst)
	}
}

func peerDownlinkLoss(peer *webrtc.Peer) (loss10 int, ok bool) {
	loss10, _, _, ok = peer.DownlinkQuality()
	return loss10, ok
}
