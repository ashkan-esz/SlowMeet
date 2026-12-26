package signaling

import (
	"fmt"
	"time"
)

// PublishStream is one stream a participant uploads: the profile it sends
// with and the rate it measures. The browser fills it from its own sender
// settings and outbound RTP statistics.
type PublishStream struct {
	// Profile names the sending profile: a camera ladder step (or custom) for
	// the camera, an audio upload quality for the microphone, empty for the
	// screen share. Auto says the browser picks it from the network.
	Profile string `json:"profile,omitempty"`
	Auto    bool   `json:"auto,omitempty"`
	// Off says the stream is set up but not uploading now (camera off or
	// paused, microphone muted); the profile is what it would send with.
	Off bool `json:"off,omitempty"`
	// Width, Height and FPS are what the encoder sends (video only).
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	FPS    int `json:"fps,omitempty"`
	// TargetKbps is the sender's bitrate ceiling; Kbps is the measured upload
	// rate, -1 when not measured yet.
	TargetKbps int `json:"target_kbps,omitempty"`
	Kbps       int `json:"kbps"`
}

// PublishStats is everything one participant uploads. A nil stream is one
// the participant has not set up; a stream it has set up but is not sending
// now is reported with Off.
type PublishStats struct {
	Camera *PublishStream `json:"camera,omitempty"`
	Screen *PublishStream `json:"screen,omitempty"`
	Audio  *PublishStream `json:"audio,omitempty"`
}

const (
	// maxPublishDimension bounds a reported frame side; screen captures of
	// large displays exceed the camera presets.
	maxPublishDimension = 8192
	maxPublishFPS       = 120
	// publishStatsMinInterval bounds how often a change in a participant's
	// measured rate or frame rate is relayed to the room. Profile changes
	// (a stream starting or stopping, a new step or size) go out at once.
	publishStatsMinInterval = 2 * time.Second
	// publishStatsMinKbpsStep and publishStatsKbpsStepPercent are the smallest
	// rate change worth relaying: whichever is larger.
	publishStatsMinKbpsStep     = 8
	publishStatsKbpsStepPercent = 15
	// publishStatsFPSStep is the smallest frame-rate change worth relaying;
	// encoders wander by a frame or two every second.
	publishStatsFPSStep = 3
	// publishRTTMinInterval, publishRTTMinStepMs and publishRTTStepPercent
	// bound how often a change in a participant's round trip is relayed on
	// its own: at most once per interval, and only past the larger step.
	publishRTTMinInterval = 5 * time.Second
	publishRTTMinStepMs   = 20
	publishRTTStepPercent = 20
)

var (
	cameraPublishProfiles = map[string]struct{}{
		"very-slow": {}, "slow": {}, "normal": {}, "high": {}, "very-good": {}, "ultra": {}, "custom": {},
	}
	audioPublishProfiles = map[string]struct{}{
		"": {}, "low": {}, "standard": {}, "good": {}, "high": {}, "best": {}, "studio": {}, "max": {},
	}
)

func (p *PublishStats) validate() error {
	if p == nil {
		return nil
	}
	if s := p.Camera; s != nil {
		if _, ok := cameraPublishProfiles[s.Profile]; !ok {
			return fmt.Errorf("publish camera profile is invalid")
		}
		if err := s.validateVideo("camera"); err != nil {
			return err
		}
	}
	if s := p.Screen; s != nil {
		if s.Profile != "" || s.Auto || s.Off {
			return fmt.Errorf("publish screen carries no profile")
		}
		if err := s.validateVideo("screen"); err != nil {
			return err
		}
	}
	if s := p.Audio; s != nil {
		if _, ok := audioPublishProfiles[s.Profile]; !ok {
			return fmt.Errorf("publish audio profile is invalid")
		}
		if s.Width != 0 || s.Height != 0 || s.FPS != 0 {
			return fmt.Errorf("publish audio carries no frame size")
		}
		if s.TargetKbps < 0 || s.TargetKbps > maxReportedAudioKbps || s.Kbps < -1 || s.Kbps > maxReportedAudioKbps {
			return fmt.Errorf("publish audio contains invalid values")
		}
	}
	return nil
}

func (s *PublishStream) validateVideo(kind string) error {
	if s.Width < 0 || s.Width > maxPublishDimension || s.Height < 0 || s.Height > maxPublishDimension ||
		s.FPS < 0 || s.FPS > maxPublishFPS ||
		s.TargetKbps < 0 || s.TargetKbps > maxReportedVideoKbps || s.Kbps < -1 || s.Kbps > maxReportedVideoKbps {
		return fmt.Errorf("publish %s contains invalid values", kind)
	}
	return nil
}

func clonePublishStream(s *PublishStream) *PublishStream {
	if s == nil {
		return nil
	}
	copied := *s
	return &copied
}

// publishStatsState is what the room was last told about one participant's
// uploads.
type publishStatsState struct {
	sent    PublishStats
	sentAt  time.Time
	relayed bool
	// rttMs is the participant's last reported round trip to this server,
	// zero while unknown. sentRTTMs and sentRTTAt are what the room was last
	// told; they are kept apart from sentAt so a round-trip relay never holds
	// back an upload change, which the browser reports only once.
	rttMs     int
	sentRTTMs int
	sentRTTAt time.Time
}

func publishStatsMessage(participantID string, stats PublishStats, rttMs int) Message {
	return Message{Version: ProtocolVersion, Type: TypePublishStats, ParticipantID: participantID, Publish: &stats, RTTMs: rttMs}
}

// publishRTTWorthRelaying reports whether a round trip is worth a message of
// its own: the first one known at once, a later one past the step and the
// interval.
func publishRTTWorthRelaying(previous, next int, sinceLast time.Duration) bool {
	if next == 0 || next == previous {
		return false
	}
	if previous == 0 {
		return true
	}
	step := max(publishRTTMinStepMs, previous*publishRTTStepPercent/100)
	return sinceLast >= publishRTTMinInterval && absInt(previous-next) >= step
}

// publishStreamProfileChanged reports a change the room should hear at once:
// the stream started or stopped, or its profile, size or ceiling changed.
func publishStreamProfileChanged(previous, next *PublishStream) bool {
	if (previous == nil) != (next == nil) {
		return true
	}
	if previous == nil {
		return false
	}
	return previous.Profile != next.Profile || previous.Auto != next.Auto || previous.Off != next.Off ||
		previous.Width != next.Width || previous.Height != next.Height ||
		previous.TargetKbps != next.TargetKbps
}

// publishStreamRateChanged reports a measured change large enough to relay
// once publishStatsMinInterval has passed.
func publishStreamRateChanged(previous, next *PublishStream) bool {
	if previous == nil || next == nil {
		return false
	}
	if absInt(previous.FPS-next.FPS) >= publishStatsFPSStep {
		return true
	}
	if (previous.Kbps < 0) != (next.Kbps < 0) {
		return true
	}
	step := previous.Kbps * publishStatsKbpsStepPercent / 100
	if step < publishStatsMinKbpsStep {
		step = publishStatsMinKbpsStep
	}
	return absInt(previous.Kbps-next.Kbps) >= step
}

func publishStatsWorthRelaying(previous, next PublishStats, sinceLast time.Duration) bool {
	if publishStreamProfileChanged(previous.Camera, next.Camera) ||
		publishStreamProfileChanged(previous.Screen, next.Screen) ||
		publishStreamProfileChanged(previous.Audio, next.Audio) {
		return true
	}
	if sinceLast < publishStatsMinInterval {
		return false
	}
	return publishStreamRateChanged(previous.Camera, next.Camera) ||
		publishStreamRateChanged(previous.Screen, next.Screen) ||
		publishStreamRateChanged(previous.Audio, next.Audio)
}

// notePublishStats relays what one participant uploads to the rest of the
// room, for the People panel. It sends a profile change at once and a rate
// change at most once per publishStatsMinInterval, so a full room does not
// trade every participant's per-second report with every other participant.
// A screen stream is kept only from the room's current screen sharer. The
// relayed message is a fresh copy of the validated fields, never the
// client's own message. reported is nil when the uploads did not change.
//
// Each message also carries the participant's round trip to this server,
// from which viewers estimate its delay (see publishRTTWorthRelaying). rttMs
// is -1 while the browser has not measured one; the last one known stands.
func (h *Hub) notePublishStats(c *client, reported *PublishStats, rttMs int, now time.Time) {
	participantID := c.participant.ID
	if participantID == "" || (reported == nil && rttMs < 0) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, member := h.roomMembers[c]; !member {
		return
	}
	state := h.publishStats[participantID]
	if state == nil {
		state = &publishStatsState{}
		h.publishStats[participantID] = state
	}
	if rttMs >= 0 {
		// Zero means unknown on the wire, so a round trip under 1 ms is 1.
		state.rttMs = max(1, rttMs)
	}
	uploadsChanged := false
	if reported != nil {
		next := PublishStats{
			Camera: clonePublishStream(reported.Camera),
			Audio:  clonePublishStream(reported.Audio),
		}
		if h.screenSharer == c {
			next.Screen = clonePublishStream(reported.Screen)
		}
		if !state.relayed || publishStatsWorthRelaying(state.sent, next, now.Sub(state.sentAt)) {
			state.sent, state.sentAt, state.relayed = next, now, true
			uploadsChanged = true
		}
	}
	// Until the uploads are relayed once there is no row to add a delay to.
	if !uploadsChanged && (!state.relayed ||
		!publishRTTWorthRelaying(state.sentRTTMs, state.rttMs, now.Sub(state.sentRTTAt))) {
		return
	}
	state.sentRTTMs, state.sentRTTAt = state.rttMs, now
	// Sent under h.mu so a panel opening (setPublishStatsSubscription) and
	// this relay cannot both miss or both carry the change. Only open People
	// panels are sent it: with every panel closed a report costs no traffic.
	var msg *Message
	for member := range h.roomMembers {
		if member == c || !member.wantsPublishStats {
			continue
		}
		if msg == nil {
			m := publishStatsMessage(participantID, state.sent, state.rttMs)
			m.prepare()
			msg = &m
		}
		_ = member.writePrepared(msg)
	}
}

// setPublishStatsSubscription records whether c's People panel is open. On
// opening, c is sent everyone's current uploads; from then on it gets each
// relayed change until it closes the panel or its connection ends.
func (h *Hub) setPublishStatsSubscription(c *client, subscribed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, member := h.roomMembers[c]; !member || c.wantsPublishStats == subscribed {
		return
	}
	c.wantsPublishStats = subscribed
	if !subscribed {
		return
	}
	for participantID, stats := range h.publishStats {
		if participantID == c.participant.ID || !stats.relayed {
			continue
		}
		if _, ok := h.announced[participantID]; !ok {
			continue
		}
		_ = c.write(publishStatsMessage(participantID, stats.sent, stats.rttMs))
	}
}
