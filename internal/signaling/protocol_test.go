package signaling

import (
	"encoding/json"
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
	values := []struct{ loss, jitter int }{{0, 0}, {1, 0}, {0, 1}, {10, 25}, {1000, 0}, {0, 123456}, {-3, -4}}
	for _, id := range ids {
		for _, v := range values {
			want, err := json.Marshal(Message{
				Version: ProtocolVersion, Type: TypeDownlinkQuality, ParticipantID: id,
				PacketLoss10: v.loss, JitterMs: v.jitter,
			})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got := appendDownlinkQuality(nil, id, v.loss, v.jitter)
			if string(got) != string(want) {
				t.Errorf("appendDownlinkQuality(%q, %d, %d) = %s, json.Marshal = %s", id, v.loss, v.jitter, got, want)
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
