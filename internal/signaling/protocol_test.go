package signaling

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestValidateJoinMessage(t *testing.T) {
	t.Parallel()
	msg := Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"}
	if err := msg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsOversizedReconnectToken(t *testing.T) {
	t.Parallel()
	msg := Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan",
		ReconnectToken: string(make([]byte, 129)),
	}
	if err := msg.Validate(); err == nil {
		t.Fatal("oversized reconnect token was accepted")
	}
}

func TestValidateRejectsUnknownOrMalformedMessage(t *testing.T) {
	t.Parallel()
	cases := []Message{
		{Version: 2, Type: TypeJoin, Name: "Ashkan"},
		{Version: ProtocolVersion, Type: "unknown", Name: "Ashkan"},
		{Version: ProtocolVersion, Type: TypeJoin},
	}
	for _, msg := range cases {
		if err := msg.Validate(); err == nil {
			t.Errorf("Validate(%+v) succeeded, want error", msg)
		}
	}
}

func TestValidateMediaStateRequiresParticipantAndState(t *testing.T) {
	t.Parallel()
	enabled := true
	if err := (Message{
		Version: ProtocolVersion, Type: TypeMediaState,
		ParticipantID: "participant-1", AudioEnabled: &enabled,
	}).Validate(); err != nil {
		t.Fatalf("valid media state rejected: %v", err)
	}
	if err := (Message{Version: ProtocolVersion, Type: TypeMediaState}).Validate(); err == nil {
		t.Fatal("media state without participant/state was accepted")
	}
}

func TestValidateMediaStateVideoFacing(t *testing.T) {
	t.Parallel()
	enabled := true
	for _, tc := range []struct {
		facing string
		valid  bool
	}{
		{"", true},
		{VideoFacingUser, true},
		{VideoFacingEnvironment, true},
		{"left", false},
		{"Environment", false},
		{"user ", false},
	} {
		err := (Message{
			Version: ProtocolVersion, Type: TypeMediaState,
			ParticipantID: "participant-1", VideoEnabled: &enabled, VideoFacing: tc.facing,
		}).Validate()
		if tc.valid && err != nil {
			t.Errorf("video_facing %q rejected: %v", tc.facing, err)
		}
		if !tc.valid && err == nil {
			t.Errorf("video_facing %q accepted", tc.facing)
		}
	}
}

func TestMediaStateCarriesVideoPaused(t *testing.T) {
	t.Parallel()
	videoEnabled := false
	paused := true
	original := Message{
		Version: ProtocolVersion, Type: TypeMediaState,
		ParticipantID: "participant-1", VideoEnabled: &videoEnabled, VideoPaused: &paused,
	}
	payload, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal media state: %v", err)
	}
	var decoded Message
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal media state: %v", err)
	}
	if decoded.VideoPaused == nil || !*decoded.VideoPaused {
		t.Fatalf("video_paused was not preserved: %+v", decoded)
	}
}

func TestMediaStreamIDIsOptionalAndBounded(t *testing.T) {
	t.Parallel()
	active := true
	message := Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: "p1", ScreenShareActive: &active,
		MediaStreamID: "screen-stream-1",
	}
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("marshal screen share: %v", err)
	}
	var decoded Message
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal screen share: %v", err)
	}
	if decoded.MediaStreamID != message.MediaStreamID {
		t.Fatalf("media stream id = %q, want %q", decoded.MediaStreamID, message.MediaStreamID)
	}
	if err := (Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: "p1", ScreenShareActive: &active,
		MediaStreamID: string(make([]byte, 129)),
	}).Validate(); err == nil {
		t.Fatal("oversized media stream id was accepted")
	}
	if err := (Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: "p1", ScreenShareActive: &active,
	}).Validate(); err != nil {
		t.Fatalf("missing optional media stream id rejected: %v", err)
	}
}

func TestValidateNetworkState(t *testing.T) {
	t.Parallel()
	valid := Message{
		Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: "p1",
		RTTMs: 180, PacketLoss10: 25, JitterMs: 12, VideoKbps: 300, AudioKbps: 40,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid network state rejected: %v", err)
	}
	unknown := valid
	unknown.RTTMs = -1
	unknown.PacketLoss10 = -1
	unknown.JitterMs = -1
	unknown.VideoKbps = -1
	unknown.AudioKbps = -1
	if err := unknown.Validate(); err != nil {
		t.Fatalf("unknown network values should be accepted: %v", err)
	}
	invalid := valid
	invalid.PacketLoss10 = 1001
	if err := invalid.Validate(); err == nil {
		t.Fatal("out-of-range packet loss was accepted")
	}
}

func TestValidateNetworkStateThroughputBounds(t *testing.T) {
	t.Parallel()
	base := Message{
		Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: "p1",
	}
	cases := []struct {
		name      string
		videoKbps int
		audioKbps int
		wantErr   bool
	}{
		{name: "video at limit", videoKbps: 25_000, audioKbps: 40},
		{name: "video above limit", videoKbps: 25_001, audioKbps: 40, wantErr: true},
		{name: "audio at limit", videoKbps: 300, audioKbps: 1_024},
		{name: "audio above limit", videoKbps: 300, audioKbps: 1_025, wantErr: true},
		{name: "unknown sentinels", videoKbps: -1, audioKbps: -1},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			message := base
			message.VideoKbps = test.videoKbps
			message.AudioKbps = test.audioKbps
			err := message.Validate()
			if test.wantErr && err == nil {
				t.Fatal("out-of-range throughput was accepted")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("valid throughput was rejected: %v", err)
			}
		})
	}
}

func TestValidateScreenShareRequest(t *testing.T) {
	t.Parallel()
	active := true
	if err := (Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: "p1", ScreenShareActive: &active,
	}).Validate(); err != nil {
		t.Fatalf("valid screen-share request rejected: %v", err)
	}
	if err := (Message{Version: ProtocolVersion, Type: TypeScreenShare, ParticipantID: "p1"}).Validate(); err == nil {
		t.Fatal("screen-share request without state was accepted")
	}
}

func TestValidateChatMessage(t *testing.T) {
	t.Parallel()
	valid := Message{
		Version: ProtocolVersion, Type: TypeChat,
		ParticipantID: "p1", ChatText: "Hello room",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid chat message rejected: %v", err)
	}
	for _, invalid := range []Message{
		{Version: ProtocolVersion, Type: TypeChat, ChatText: "Hello room"},
		{Version: ProtocolVersion, Type: TypeChat, ParticipantID: "p1", ChatText: "   "},
		{Version: ProtocolVersion, Type: TypeChat, ParticipantID: "p1", ChatText: string(make([]rune, 501))},
	} {
		if err := invalid.Validate(); err == nil {
			t.Errorf("Validate(%+v) succeeded, want error", invalid)
		}
	}
}

func TestValidateReactionMessage(t *testing.T) {
	t.Parallel()
	valid := Message{
		Version: ProtocolVersion, Type: TypeReaction,
		ParticipantID: "p1", Emoji: "🎉",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid reaction rejected: %v", err)
	}
	for _, invalid := range []Message{
		{Version: ProtocolVersion, Type: TypeReaction, Emoji: "🎉"},
		{Version: ProtocolVersion, Type: TypeReaction, ParticipantID: "p1"},
		{Version: ProtocolVersion, Type: TypeReaction, ParticipantID: "p1", Emoji: "🦄"},
	} {
		if err := invalid.Validate(); err == nil {
			t.Errorf("invalid reaction %+v was accepted", invalid)
		}
	}
}

func TestValidateReactionRejectsOversizedEmoji(t *testing.T) {
	t.Parallel()
	msg := Message{
		Version: ProtocolVersion, Type: TypeReaction,
		ParticipantID: "p1", Emoji: string([]rune("🎉🎉🎉🎉🎉🎉🎉")),
	}
	if err := msg.Validate(); err == nil {
		t.Fatal("oversized reaction was accepted")
	}
}

func TestValidateHandStateMessage(t *testing.T) {
	t.Parallel()
	raised := true
	if err := (Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: "p1", HandRaised: &raised,
	}).Validate(); err != nil {
		t.Fatalf("valid hand state rejected: %v", err)
	}
	for _, invalid := range []Message{
		{Version: ProtocolVersion, Type: TypeHandState},
		{Version: ProtocolVersion, Type: TypeHandState, ParticipantID: "p1"},
	} {
		if err := invalid.Validate(); err == nil {
			t.Errorf("Validate(%+v) succeeded, want error", invalid)
		}
	}
}

func TestVideoSubscriptionsMessageIsBoundedAndAllowsEmptyList(t *testing.T) {
	t.Parallel()
	message := Message{
		Version: ProtocolVersion, Type: TypeVideoSubscriptions,
		CameraParticipantIDs: []string{"camera-1", "camera-2"},
	}
	if err := message.Validate(); err != nil {
		t.Fatalf("valid video subscriptions rejected: %v", err)
	}
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("marshal video subscriptions: %v", err)
	}
	var decoded Message
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal video subscriptions: %v", err)
	}
	if len(decoded.CameraParticipantIDs) != 2 || decoded.CameraParticipantIDs[1] != "camera-2" {
		t.Fatalf("decoded camera ids = %v", decoded.CameraParticipantIDs)
	}
	if err := (Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions}).Validate(); err != nil {
		t.Fatalf("empty subscription list should be valid: %v", err)
	}
	for _, layer := range []string{"low", "medium", "high"} {
		if err := (Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions, CameraLayer: layer}).Validate(); err != nil {
			t.Errorf("camera layer %q rejected: %v", layer, err)
		}
	}
	if err := (Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions, CameraLayer: "ultra"}).Validate(); err == nil {
		t.Fatal("unknown camera layer was accepted")
	}
	for _, ids := range [][]string{
		make([]string, MaxCameraSubscriptions+1),
		{"   "},
		{string(make([]byte, 129))},
	} {
		if err := (Message{
			Version: ProtocolVersion, Type: TypeVideoSubscriptions,
			CameraParticipantIDs: ids,
		}).Validate(); err == nil {
			t.Errorf("invalid camera subscription list %v was accepted", ids)
		}
	}
}

func TestVideoSubscriptionsCameraLayerOverrides(t *testing.T) {
	t.Parallel()
	ids := []string{"camera-1", "camera-2"}
	valid := Message{
		Version: ProtocolVersion, Type: TypeVideoSubscriptions,
		CameraParticipantIDs: ids, CameraLayer: "medium",
		CameraLayers: map[string]string{"camera-1": "high", "camera-2": "low"},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid camera layer overrides rejected: %v", err)
	}
	payload, err := json.Marshal(valid)
	if err != nil {
		t.Fatalf("marshal camera layer overrides: %v", err)
	}
	var decoded Message
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal camera layer overrides: %v", err)
	}
	if decoded.CameraLayers["camera-1"] != "high" || decoded.CameraLayers["camera-2"] != "low" {
		t.Fatalf("decoded camera layers = %v", decoded.CameraLayers)
	}
	// Omitted from the JSON when empty, so older clients' messages are unchanged.
	if strings.Contains(string(mustMarshal(t, Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions})), "camera_layers") {
		t.Fatal("empty camera_layers was serialized")
	}

	invalid := map[string]Message{
		"unknown layer": {CameraParticipantIDs: ids, CameraLayers: map[string]string{"camera-1": "ultra"}},
		"empty layer":   {CameraParticipantIDs: ids, CameraLayers: map[string]string{"camera-1": ""}},
		"blank id":      {CameraParticipantIDs: ids, CameraLayers: map[string]string{"  ": "low"}},
		"oversized id":  {CameraParticipantIDs: ids, CameraLayers: map[string]string{string(make([]byte, 129)): "low"}},
		"more entries than cameras": {
			CameraParticipantIDs: ids,
			CameraLayers:         map[string]string{"camera-1": "low", "camera-2": "low", "camera-3": "low"},
		},
		"overrides without cameras": {CameraLayers: map[string]string{"camera-1": "low"}},
		"too many entries": {
			CameraParticipantIDs: numberedCameraIDs(MaxCameraLayerOverrides + 1),
			CameraLayers:         numberedCameraLayers(MaxCameraLayerOverrides + 1),
		},
	}
	for name, message := range invalid {
		message.Version = ProtocolVersion
		message.Type = TypeVideoSubscriptions
		if err := message.Validate(); err == nil {
			t.Errorf("%s: invalid camera layer overrides were accepted", name)
		}
	}
	// The cap itself is allowed when every entry is a listed camera.
	capped := Message{
		Version: ProtocolVersion, Type: TypeVideoSubscriptions,
		CameraParticipantIDs: numberedCameraIDs(MaxCameraLayerOverrides),
		CameraLayers:         numberedCameraLayers(MaxCameraLayerOverrides),
	}
	if err := capped.Validate(); err != nil {
		t.Fatalf("camera layer overrides at the cap rejected: %v", err)
	}
}

// numberedCameraIDs returns n distinct camera participant IDs.
func numberedCameraIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("camera-%d", i)
	}
	return ids
}

// numberedCameraLayers maps each of numberedCameraIDs(n) to "low".
func numberedCameraLayers(n int) map[string]string {
	layers := make(map[string]string, n)
	for _, id := range numberedCameraIDs(n) {
		layers[id] = "low"
	}
	return layers
}

func mustMarshal(t *testing.T, message Message) []byte {
	t.Helper()
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("marshal message: %v", err)
	}
	return payload
}

func TestValidateRejectsEmptySDPAndCandidate(t *testing.T) {
	t.Parallel()
	for _, msg := range []Message{
		{Version: ProtocolVersion, Type: TypeOffer},
		{Version: ProtocolVersion, Type: TypeAnswer},
		{Version: ProtocolVersion, Type: TypeCandidate},
	} {
		if err := msg.Validate(); err == nil {
			t.Errorf("Validate(%+v) succeeded, want error", msg)
		}
	}
}

func TestValidateAcceptsEndOfCandidates(t *testing.T) {
	t.Parallel()
	mline := uint16(0)
	message := Message{
		Version: ProtocolVersion, Type: TypeCandidate,
		SDPMLineIndex: &mline,
	}
	if err := message.Validate(); err != nil {
		t.Fatalf("valid end-of-candidates message rejected: %v", err)
	}
}

func TestReadMessageRejectsUnknownAndTrailingJSON(t *testing.T) {
	t.Parallel()
	cases := []string{
		`{"version":1,"type":"join","name":"Ashkan","unexpected":true}`,
		`{"version":1,"type":"join","name":"Ashkan"}{"version":1,"type":"join","name":"Ali"}`,
		`{"version":1,"type":"join","name":"Ashkan"}}`,
		`{"version":1,"type":"join","name":"Ashkan"} garbage`,
		`{"version":1,"type":"join","name":"Ashkan"}x`,
		`{"version":1,"type":"join","name":"Ashkan"}]`,
	}
	for _, payload := range cases {
		var message Message
		if err := decodeMessage([]byte(payload), &message); err == nil {
			t.Fatalf("decodeMessage(%s) succeeded, want error", payload)
		}
	}
	// Trailing JSON whitespace is not data.
	var message Message
	if err := decodeMessage([]byte("{\"version\":1,\"type\":\"join\",\"name\":\"Ashkan\"} \t\r\n"), &message); err != nil {
		t.Fatalf("decodeMessage with trailing whitespace: %v", err)
	}
}

func TestAppendDownlinkQualityMatchesJSONMarshal(t *testing.T) {
	t.Parallel()
	ids := []string{"", "p1", "participant-with-dashes_1", `quote"and\slash`, "<b>&amp;</b>", "tab\there", "naïve", "line sep", "\xff\xfe"}
	values := []struct{ loss, jitter, queue int }{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {10, 25, 340}, {1000, 0, 0}, {0, 123456, 0}, {0, 0, 4_000_000}, {-3, -4, -5}}
	for _, id := range ids {
		for _, v := range values {
			want, err := json.Marshal(Message{
				Version: ProtocolVersion, Type: TypeDownlinkQuality, ParticipantID: id,
				PacketLoss10: v.loss, JitterMs: v.jitter, QueueDelayMs: v.queue,
			})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got := appendDownlinkQuality(nil, id, v.loss, v.jitter, v.queue)
			if string(got) != string(want) {
				t.Errorf("appendDownlinkQuality(%q, %d, %d, %d) = %s, json.Marshal = %s", id, v.loss, v.jitter, v.queue, got, want)
			}
		}
	}
}

func TestAppendSourceQualityMatchesJSONMarshal(t *testing.T) {
	t.Parallel()
	ids := []string{"", "abc", "quote\"and\\slash <>& naïve \x01"}
	values := []int{0, -1, 7, 1000, 120000}
	for _, id := range ids {
		for _, loss := range values {
			for _, jitter := range values {
				for _, audioJitter := range values {
					for _, audioLoss := range values {
						state := &sourceQualityState{
							sentLoss10: loss, sentJitterMs: jitter,
							sentAudioJitterMs: audioJitter, sentAudioLoss10: audioLoss,
						}
						want, err := json.Marshal(sourceQualityMessage(id, state))
						if err != nil {
							t.Fatalf("marshal: %v", err)
						}
						got := appendSourceQuality(nil, id, loss, jitter, audioJitter, audioLoss)
						if string(got) != string(want) {
							t.Errorf("appendSourceQuality(%q, %d, %d, %d, %d) = %s, json.Marshal = %s",
								id, loss, jitter, audioJitter, audioLoss, got, want)
						}
					}
				}
			}
		}
	}
}

func TestValidateICERestartReason(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"", ICERestartReasonRotate, ICERestartReasonSwitch} {
		if err := (Message{Version: ProtocolVersion, Type: TypeICERestart, Reason: reason}).Validate(); err != nil {
			t.Errorf("reason %q rejected: %v", reason, err)
		}
	}
	if err := (Message{Version: ProtocolVersion, Type: TypeICERestart, Reason: "because"}).Validate(); err == nil {
		t.Error("unknown ice_restart reason was accepted")
	}
}

func TestAutomaticDefaultsAreEncodedOnlyWhenSet(t *testing.T) {
	t.Parallel()
	chat, err := json.Marshal(Message{Version: ProtocolVersion, Type: TypeChat, ChatText: "hello"})
	if err != nil {
		t.Fatalf("marshal chat: %v", err)
	}
	for _, key := range []string{"default_video_bitrate", "default_screen_fps", "default_screen_bitrate",
		"max_camera_quality", "max_screen_fps"} {
		if strings.Contains(string(chat), key) {
			t.Errorf("chat message carries %s: %s", key, chat)
		}
	}
	zero := 0
	update, err := json.Marshal(Message{
		Version: ProtocolVersion, Type: TypeConfigUpdate,
		DefaultVideoBitrate: &zero, DefaultScreenFPS: &zero, DefaultScreenBitrate: &zero,
	})
	if err != nil {
		t.Fatalf("marshal config_update: %v", err)
	}
	for _, field := range []string{`"default_video_bitrate":0`, `"default_screen_fps":0`, `"default_screen_bitrate":0`} {
		if !strings.Contains(string(update), field) {
			t.Errorf("config_update lacks %s: %s", field, update)
		}
	}
}
