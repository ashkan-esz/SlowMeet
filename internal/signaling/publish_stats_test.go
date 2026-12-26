package signaling

import (
	"testing"
	"time"
)

func TestValidatePublishStats(t *testing.T) {
	t.Parallel()
	camera := func(edit func(*PublishStream)) *PublishStats {
		stream := &PublishStream{Profile: "normal", Auto: true, Width: 640, Height: 360, FPS: 15, TargetKbps: 400, Kbps: 320}
		edit(stream)
		return &PublishStats{Camera: stream}
	}
	screen := func(edit func(*PublishStream)) *PublishStats {
		stream := &PublishStream{Width: 1920, Height: 1080, FPS: 5, TargetKbps: 1200, Kbps: 600}
		edit(stream)
		return &PublishStats{Screen: stream}
	}
	audio := func(edit func(*PublishStream)) *PublishStats {
		stream := &PublishStream{Profile: "good", TargetKbps: 48, Kbps: 40}
		edit(stream)
		return &PublishStats{Audio: stream}
	}
	cases := []struct {
		name    string
		publish *PublishStats
		wantErr bool
	}{
		{name: "absent", publish: nil},
		{name: "nothing sent", publish: &PublishStats{}},
		{name: "camera", publish: camera(func(*PublishStream) {})},
		{name: "camera off", publish: camera(func(s *PublishStream) { s.Off, s.Kbps = true, 0 })},
		{name: "camera custom", publish: camera(func(s *PublishStream) { s.Profile = "custom" })},
		{name: "camera unknown rate", publish: camera(func(s *PublishStream) { s.Kbps = -1 })},
		{name: "camera unknown profile", publish: camera(func(s *PublishStream) { s.Profile = "<b>" }), wantErr: true},
		{name: "camera empty profile", publish: camera(func(s *PublishStream) { s.Profile = "" }), wantErr: true},
		{name: "camera width at limit", publish: camera(func(s *PublishStream) { s.Width = maxPublishDimension })},
		{name: "camera width above limit", publish: camera(func(s *PublishStream) { s.Width = maxPublishDimension + 1 }), wantErr: true},
		{name: "camera negative height", publish: camera(func(s *PublishStream) { s.Height = -1 }), wantErr: true},
		{name: "camera fps above limit", publish: camera(func(s *PublishStream) { s.FPS = maxPublishFPS + 1 }), wantErr: true},
		{name: "camera rate at limit", publish: camera(func(s *PublishStream) { s.Kbps = maxReportedVideoKbps })},
		{name: "camera rate above limit", publish: camera(func(s *PublishStream) { s.Kbps = maxReportedVideoKbps + 1 }), wantErr: true},
		{name: "camera rate below sentinel", publish: camera(func(s *PublishStream) { s.Kbps = -2 }), wantErr: true},
		{name: "camera ceiling above limit", publish: camera(func(s *PublishStream) { s.TargetKbps = maxReportedVideoKbps + 1 }), wantErr: true},
		{name: "screen", publish: screen(func(*PublishStream) {})},
		{name: "screen with profile", publish: screen(func(s *PublishStream) { s.Profile = "normal" }), wantErr: true},
		{name: "screen off", publish: screen(func(s *PublishStream) { s.Off = true }), wantErr: true},
		{name: "screen automatic", publish: screen(func(s *PublishStream) { s.Auto = true }), wantErr: true},
		{name: "screen fps above limit", publish: screen(func(s *PublishStream) { s.FPS = maxPublishFPS + 1 }), wantErr: true},
		{name: "audio", publish: audio(func(*PublishStream) {})},
		{name: "audio automatic", publish: audio(func(s *PublishStream) { s.Profile, s.Auto = "", true })},
		{name: "audio studio", publish: audio(func(s *PublishStream) { s.Profile, s.TargetKbps, s.Kbps = "studio", 128, 120 })},
		{name: "audio max", publish: audio(func(s *PublishStream) { s.Profile, s.TargetKbps, s.Kbps = "max", 256, 250 })},
		{name: "audio unknown profile", publish: audio(func(s *PublishStream) { s.Profile = "lossless" }), wantErr: true},
		{name: "audio with frame size", publish: audio(func(s *PublishStream) { s.Width = 1 }), wantErr: true},
		{name: "audio rate at limit", publish: audio(func(s *PublishStream) { s.Kbps = maxReportedAudioKbps })},
		{name: "audio rate above limit", publish: audio(func(s *PublishStream) { s.Kbps = maxReportedAudioKbps + 1 }), wantErr: true},
		{name: "audio ceiling above limit", publish: audio(func(s *PublishStream) { s.TargetKbps = maxReportedAudioKbps + 1 }), wantErr: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			message := Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: "p1", Publish: test.publish}
			err := message.Validate()
			if test.wantErr && err == nil {
				t.Fatal("invalid publish stats were accepted")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("valid publish stats were rejected: %v", err)
			}
		})
	}
}

func TestDecodeNetworkStateRejectsUnknownPublishField(t *testing.T) {
	t.Parallel()
	var message Message
	payload := []byte(`{"version":1,"type":"network_state","participant_id":"p1","publish":{"camera":{"profile":"normal","kbps":1,"label":"x"}}}`)
	if err := decodeMessage(payload, &message); err == nil {
		t.Fatal("an unknown publish field was accepted")
	}
	message = Message{}
	payload = []byte(`{"version":1,"type":"network_state","participant_id":"p1","publish":{"camera":{"profile":"normal","kbps":1}}}`)
	if err := decodeMessage(payload, &message); err != nil {
		t.Fatalf("a valid publish report was rejected: %v", err)
	}
}

func TestPublishStatsWorthRelaying(t *testing.T) {
	t.Parallel()
	base := func() PublishStats {
		return PublishStats{
			Camera: &PublishStream{Profile: "normal", Auto: true, Width: 640, Height: 360, FPS: 15, TargetKbps: 400, Kbps: 300},
			Audio:  &PublishStream{Profile: "good", TargetKbps: 48, Kbps: 40},
		}
	}
	cases := []struct {
		name      string
		edit      func(*PublishStats)
		sinceLast time.Duration
		want      bool
	}{
		{name: "unchanged", edit: func(*PublishStats) {}, sinceLast: time.Hour, want: false},
		{name: "camera stops", edit: func(p *PublishStats) { p.Camera = nil }, want: true},
		{name: "screen starts", edit: func(p *PublishStats) { p.Screen = &PublishStream{Kbps: -1} }, want: true},
		{name: "step changes", edit: func(p *PublishStats) { p.Camera.Profile = "slow" }, want: true},
		{name: "size changes", edit: func(p *PublishStats) { p.Camera.Width, p.Camera.Height = 360, 240 }, want: true},
		{name: "ceiling changes", edit: func(p *PublishStats) { p.Audio.TargetKbps = 32 }, want: true},
		{name: "camera turns off", edit: func(p *PublishStats) { p.Camera.Off = true }, want: true},
		{name: "microphone mutes", edit: func(p *PublishStats) { p.Audio.Off, p.Audio.Kbps = true, 0 }, want: true},
		{name: "automatic changes", edit: func(p *PublishStats) { p.Camera.Auto = false }, want: true},
		{name: "large rate change inside interval", edit: func(p *PublishStats) { p.Camera.Kbps = 100 }, sinceLast: time.Second, want: false},
		{name: "large rate change after interval", edit: func(p *PublishStats) { p.Camera.Kbps = 100 }, sinceLast: publishStatsMinInterval, want: true},
		{name: "small rate change after interval", edit: func(p *PublishStats) { p.Camera.Kbps = 330 }, sinceLast: time.Hour, want: false},
		{name: "change at the percent step", edit: func(p *PublishStats) { p.Camera.Kbps = 345 }, sinceLast: time.Hour, want: true},
		{name: "small audio change below the floor", edit: func(p *PublishStats) { p.Audio.Kbps = 33 }, sinceLast: time.Hour, want: false},
		{name: "audio change at the floor", edit: func(p *PublishStats) { p.Audio.Kbps = 32 }, sinceLast: time.Hour, want: true},
		{name: "rate becomes unknown", edit: func(p *PublishStats) { p.Camera.Kbps = -1 }, sinceLast: time.Hour, want: true},
		{name: "frame rate wanders", edit: func(p *PublishStats) { p.Camera.FPS = 14 }, sinceLast: time.Hour, want: false},
		{name: "frame rate drops", edit: func(p *PublishStats) { p.Camera.FPS = 10 }, sinceLast: time.Hour, want: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			next := base()
			test.edit(&next)
			if got := publishStatsWorthRelaying(base(), next, test.sinceLast); got != test.want {
				t.Fatalf("publishStatsWorthRelaying = %v, want %v", got, test.want)
			}
		})
	}
}

func (p *testParticipant) publishStatsFor(participantID string) []Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	var found []Message
	for _, msg := range p.events {
		if msg.Type == TypePublishStats && msg.ParticipantID == participantID {
			found = append(found, msg)
		}
	}
	return found
}

func (p *testParticipant) setPublishStatsSubscription(t *testing.T, subscribed bool) {
	t.Helper()
	if err := p.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypePublishStatsSubscription, Subscribed: &subscribed}); err != nil {
		t.Fatalf("send publish stats subscription: %v", err)
	}
}

func TestPublishRTTWorthRelaying(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		previous, next int
		sinceLast      time.Duration
		want           bool
	}{
		{"still unknown", 0, 0, time.Minute, false},
		{"first known goes out at once", 0, 40, 0, true},
		{"small change", 40, 55, time.Minute, false},
		{"large change too soon", 40, 90, publishRTTMinInterval - time.Millisecond, false},
		{"large change", 40, 90, publishRTTMinInterval, true},
		{"large drop", 90, 40, publishRTTMinInterval, true},
		{"step grows with the round trip", 400, 450, time.Minute, false},
		{"past the grown step", 400, 480, time.Minute, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := publishRTTWorthRelaying(test.previous, test.next, test.sinceLast); got != test.want {
				t.Fatalf("publishRTTWorthRelaying(%d, %d, %v) = %v, want %v", test.previous, test.next, test.sinceLast, got, test.want)
			}
		})
	}
}

// A round trip is relayed with unchanged uploads, and doing so does not hold
// back the next upload change, which the browser would not report again.
func TestHubRelaysRoundTripWithoutUploadChange(t *testing.T) {
	t.Parallel()
	hub, socketURL := newFourSeatHub(t, 5*time.Second)
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})
	receiver.setPublishStatsSubscription(t, true)
	var source *client
	waitWithin(t, 3*time.Second, "the receiver's panel is open", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		open := false
		for member := range hub.roomMembers {
			switch member.participant.ID {
			case sender.id:
				source = member
			case receiver.id:
				open = member.wantsPublishStats
			}
		}
		return open && source != nil
	})
	uploads := func(kbps int) *PublishStats {
		return &PublishStats{Audio: &PublishStream{Profile: "good", TargetKbps: 48, Kbps: kbps}}
	}
	start := time.Now()
	hub.notePublishStats(source, nil, 40, start) // no uploads known yet
	hub.notePublishStats(source, uploads(20), -1, start)
	hub.notePublishStats(source, nil, 200, start.Add(time.Second)) // too soon
	hub.notePublishStats(source, nil, 200, start.Add(6*time.Second))
	hub.notePublishStats(source, nil, -1, start.Add(12*time.Second)) // unknown keeps the last
	hub.notePublishStats(source, uploads(40), 200, start.Add(6*time.Second+time.Millisecond))

	waitWithin(t, 3*time.Second, "three relays", func() bool { return len(receiver.publishStatsFor(sender.id)) >= 3 })
	time.Sleep(100 * time.Millisecond)
	got := receiver.publishStatsFor(sender.id)
	want := []struct{ rttMs, kbps int }{{40, 20}, {200, 20}, {200, 40}}
	if len(got) != len(want) {
		t.Fatalf("receiver got %d publish_stats messages, want %d", len(got), len(want))
	}
	for i, message := range got {
		if message.RTTMs != want[i].rttMs || message.Publish.Audio.Kbps != want[i].kbps {
			t.Fatalf("message %d = %d ms, %d kbps, want %+v", i, message.RTTMs, message.Publish.Audio.Kbps, want[i])
		}
	}
}

func TestValidatePublishStatsSubscription(t *testing.T) {
	t.Parallel()
	if err := (Message{Version: ProtocolVersion, Type: TypePublishStatsSubscription}).Validate(); err == nil {
		t.Fatal("a subscription without a state was accepted")
	}
	subscribed := false
	if err := (Message{Version: ProtocolVersion, Type: TypePublishStatsSubscription, Subscribed: &subscribed}).Validate(); err != nil {
		t.Fatalf("a valid subscription was rejected: %v", err)
	}
}

// What a participant uploads reaches the open People panels in the room as
// publish_stats: nothing while a panel is closed, everyone's current uploads
// when it opens, then a profile change at once, an unchanged report never,
// and a screen stream only from the screen sharer, until the participant
// leaves.
func TestHubRelaysPublishStats(t *testing.T) {
	t.Parallel()
	hub, socketURL := newFourSeatHub(t, 5*time.Second)
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	closed := joinTestParticipant(t, socketURL, "Casey", "")
	waitForRoster(t, []*testParticipant{sender, receiver, closed})
	receiver.setPublishStatsSubscription(t, true)
	waitWithin(t, 3*time.Second, "the receiver's panel is open", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		for member := range hub.roomMembers {
			if member.participant.ID == receiver.id {
				return member.wantsPublishStats
			}
		}
		return false
	})

	report := func(publish *PublishStats) {
		t.Helper()
		if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id,
			RTTMs: 40, JitterMs: 3, VideoKbps: 300, AudioKbps: 30, Publish: publish}); err != nil {
			t.Fatalf("send network state: %v", err)
		}
	}
	stats := func(cameraProfile string, screen bool) *PublishStats {
		publish := &PublishStats{
			Camera: &PublishStream{Profile: cameraProfile, Auto: true, Width: 640, Height: 360, FPS: 15, TargetKbps: 400, Kbps: 310},
			Audio:  &PublishStream{Profile: "good", TargetKbps: 48, Kbps: 41},
		}
		if screen {
			publish.Screen = &PublishStream{Width: 1920, Height: 1080, FPS: 5, TargetKbps: 1200, Kbps: 700}
		}
		return publish
	}

	report(stats("normal", true))
	waitWithin(t, 3*time.Second, "the receiver is told the sender's uploads", func() bool {
		return len(receiver.publishStatsFor(sender.id)) == 1
	})
	first := receiver.publishStatsFor(sender.id)[0]
	if first.Publish == nil || first.Publish.Camera == nil || first.Publish.Audio == nil {
		t.Fatalf("relayed publish stats = %+v, want camera and audio", first.Publish)
	}
	if got := *first.Publish.Camera; got != (PublishStream{Profile: "normal", Auto: true, Width: 640, Height: 360, FPS: 15, TargetKbps: 400, Kbps: 310}) {
		t.Fatalf("relayed camera = %+v", got)
	}
	if first.Publish.Screen != nil {
		t.Fatal("a screen stream was relayed from a participant that is not the screen sharer")
	}
	if first.RTTMs != 40 {
		t.Fatalf("relayed round trip = %d ms, want 40", first.RTTMs)
	}
	if first.JitterMs != 0 || first.VideoKbps != 0 {
		t.Fatalf("the relay leaked the rest of the sender's network report: %+v", first)
	}

	// An unchanged report is not relayed again.
	report(stats("normal", false))
	time.Sleep(300 * time.Millisecond)
	if got := len(receiver.publishStatsFor(sender.id)); got != 1 {
		t.Fatalf("receiver got %d publish_stats messages, want 1 (nothing changed)", got)
	}

	// A profile change goes out at once.
	report(stats("slow", false))
	waitWithin(t, time.Second, "a profile change is relayed at once", func() bool {
		messages := receiver.publishStatsFor(sender.id)
		return len(messages) == 2 && messages[1].Publish.Camera.Profile == "slow"
	})

	// The screen sharer's screen stream is relayed.
	hub.mu.Lock()
	for member := range hub.roomMembers {
		if member.participant.ID == sender.id {
			hub.screenSharer = member
		}
	}
	hub.mu.Unlock()
	report(stats("slow", true))
	waitWithin(t, time.Second, "the screen sharer's screen is relayed", func() bool {
		messages := receiver.publishStatsFor(sender.id)
		return len(messages) == 3 && messages[2].Publish.Screen != nil && messages[2].Publish.Screen.Kbps == 700
	})
	if got := len(sender.publishStatsFor(sender.id)); got != 0 {
		t.Fatalf("the sender was told its own uploads %d times", got)
	}
	// A closed People panel is sent nothing at all.
	if got := len(closed.publishStatsFor(sender.id)); got != 0 {
		t.Fatalf("a participant with the People panel closed was sent %d publish_stats messages", got)
	}

	// Opening the panel brings the current value; closing it stops relays.
	joiner := closed
	joiner.setPublishStatsSubscription(t, true)
	waitWithin(t, 3*time.Second, "an opened panel is told the sender's uploads", func() bool {
		messages := joiner.publishStatsFor(sender.id)
		return len(messages) == 1 && messages[0].Publish.Camera.Profile == "slow" && messages[0].Publish.Screen != nil
	})
	joiner.setPublishStatsSubscription(t, false)
	time.Sleep(200 * time.Millisecond)
	report(stats("normal", true))
	waitWithin(t, time.Second, "the open panel hears the change", func() bool {
		return len(receiver.publishStatsFor(sender.id)) == 4
	})
	if got := len(joiner.publishStatsFor(sender.id)); got != 1 {
		t.Fatalf("a closed panel was sent %d publish_stats messages, want 1 (only the snapshot)", got)
	}

	// After the sender leaves, nobody is told its uploads any more.
	hub.mu.Lock()
	hub.screenSharer = nil
	hub.mu.Unlock()
	if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeLeave, ParticipantID: sender.id}); err != nil {
		t.Fatalf("send leave: %v", err)
	}
	waitWithin(t, 3*time.Second, "the sender's uploads are forgotten", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		_, kept := hub.publishStats[sender.id]
		return !kept
	})
	late := joinTestParticipant(t, socketURL, "Drew", "")
	waitForRoster(t, []*testParticipant{receiver, joiner, late})
	late.setPublishStatsSubscription(t, true)
	time.Sleep(200 * time.Millisecond)
	if got := len(late.publishStatsFor(sender.id)); got != 0 {
		t.Fatalf("a joiner after the sender left was told its uploads %d times", got)
	}
}
