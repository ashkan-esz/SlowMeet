package media

// DownlinkQuality reports what participantID's download loses and queues of
// the packets the SFU sends it, measured from that participant's own
// transport-cc feedback (webrtc.Peer.DownlinkQuality): loss in tenths of a
// percent, jitter in milliseconds and the queueing delay in milliseconds
// (webrtc.Peer.DownlinkQueueDelay), or -1 for all three without a
// measurement. Unlike a receiver's estimate from its inbound streams,
// nothing of any sender's uplink is in it.
func (r *Router) DownlinkQuality(participantID string) (loss10, jitterMs, queueMs int) {
	r.mu.RLock()
	peer := r.peers[participantID]
	r.mu.RUnlock()
	loss10, jitterMs, _, ok := peer.DownlinkQuality()
	if !ok {
		return -1, -1, -1
	}
	if queueMs, ok = peer.DownlinkQueueDelay(); !ok {
		queueMs = 0
	}
	return loss10, jitterMs, queueMs
}
