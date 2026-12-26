package signaling

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"SlowMeet/internal/meeting"
)

type ChatHistoryEntry struct {
	ID            string    `json:"id"`
	ParticipantID string    `json:"participant_id,omitempty"`
	Author        string    `json:"author"`
	Text          string    `json:"text"`
	Timestamp     time.Time `json:"timestamp"`
}

const (
	ProtocolVersion  = 1
	TypeJoin         = "join"
	TypeLeave        = "leave"
	TypeParticipant  = "participant"
	TypeJoined       = "participant_joined"
	TypeLeft         = "participant_left"
	TypeOffer        = "offer"
	TypeAnswer       = "answer"
	TypeCandidate    = "candidate"
	TypeICERestart   = "ice_restart"
	TypeMediaState   = "media_state"
	TypeHandState    = "hand_state"
	TypeNetworkState = "network_state"
	// TypeSourceQuality is sent by the server only: another participant's
	// reported uplink loss and jitter, so receivers do not charge a sender's
	// bad uplink to their own link.
	TypeSourceQuality = "source_quality"
	// TypeDownlinkQuality is sent by the server only, to one participant:
	// what that participant's own download loses (packet_loss10) and queues
	// (jitter_ms, and queue_delay_ms for a queue that does not empty) of the
	// packets the SFU sends it, from its transport-cc feedback. It replaces the participant's estimate from its inbound
	// streams, which every sender's uplink trouble leaks into.
	TypeDownlinkQuality = "downlink_quality"
	// TypeViewersOverloaded is sent by the server only, to one participant:
	// whether every receiver of that participant's video (a camera without
	// simulcast, or a screen share) takes it on an overloaded download
	// (media.Router.SourcesWithViewersOverloaded). Lowering what it sends
	// then costs no viewer anything, and in a two-person call it keeps the
	// camera the one viewer would otherwise drop. Sent every second while
	// true and once when it ends; it does not ride on downlink_quality,
	// which a publisher receiving nothing never gets.
	TypeViewersOverloaded = "viewers_overloaded"
	// TypePublishStats is sent by the server only: what another participant
	// uploads (camera, screen share and microphone), each stream's profile
	// and measured rate, from that participant's own network_state report.
	// Its rtt_ms is that participant's round trip to this server, left out
	// while unknown; the People panel shows the uploads and estimates each
	// participant's delay from the round trip.
	TypePublishStats = "publish_stats"
	// TypePublishStatsSubscription is sent by a client when it opens
	// (subscribed true) or closes (false) its People panel. Only subscribed
	// clients are sent publish_stats, so a closed panel costs nothing.
	TypePublishStatsSubscription = "publish_stats_subscription"
	// TypePing is sent by a client that has heard nothing for a while, and
	// answered at once with TypePong. Browsers do not show a page the
	// WebSocket's own ping frames, so without these a page cannot tell a
	// quiet connection from one whose path has silently died.
	TypePing               = "ping"
	TypePong               = "pong"
	TypeVideoSubscriptions = "set_video_subscriptions"
	TypeScreenShare        = "screen_share"
	TypeScreenState        = "screen_share_state"
	TypeConfigUpdate       = "config_update"
	// TypeVideoCodecState tells the room which video codecs every current
	// participant can decode (server to client only).
	TypeVideoCodecState    = "video_codec_state"
	TypeChat               = "chat_message"
	TypeReaction           = "emoji_reaction"
	TypeRoomFull           = "room_full"
	TypeError              = "error"
	MaxCameraSubscriptions = 64
	// MaxCameraLayerOverrides caps the per-sender layer overrides one
	// subscription message may carry (camera_layers).
	MaxCameraLayerOverrides = 16
	maxReportedVideoKbps    = 25_000
	maxReportedAudioKbps    = 1_024
)

var approvedReactionEmojis = map[string]struct{}{
	"👍": {}, "👎": {}, "❤️": {}, "😂": {}, "🎉": {}, "😮": {},
	"👏": {}, "🙌": {}, "🔥": {}, "💯": {}, "😢": {}, "🤔": {},
}

// Which way a participant's camera faces, carried in media_state's
// video_facing so viewers mirror a front camera and show a back camera as it
// is. Empty when the camera does not report a direction (desktop webcams).
// minJoinIDLength keeps a join_id long enough that it cannot be guessed.
const minJoinIDLength = 32

const (
	VideoFacingUser        = "user"
	VideoFacingEnvironment = "environment"
)

// Planned ICE restarts, as opposed to recovery from a failed path: a relay
// rotation onto fresh TURN connections, or a connection-method switch.
const (
	ICERestartReasonRotate = "rotate"
	ICERestartReasonSwitch = "switch"

	// ErrorCodeICERestartRateLimited marks the error sent when an ice_restart
	// request exceeds the per-client burst limit.
	ErrorCodeICERestartRateLimited = "ice_restart_rate_limited"

	// ErrorCodeRoomStateRateLimited marks the error sent when a room-wide
	// state update (media, network, screen share, and similar) is rate limited.
	ErrorCodeRoomStateRateLimited = "room_state_rate_limited"
	// ErrorCodeChatRateLimited marks the error sent when a chat message is
	// rate limited and was not delivered.
	ErrorCodeChatRateLimited = "chat_rate_limited"
	// ErrorCodeOfferRateLimited marks the error sent when an offer exceeds the
	// per-client offer limit.
	ErrorCodeOfferRateLimited = "offer_rate_limited"
	// ErrorCodeOfferRejected marks the error sent when the server cannot apply
	// or answer a client offer.
	ErrorCodeOfferRejected = "offer_rejected"
)

type Message struct {
	Version        int    `json:"version"`
	Type           string `json:"type"`
	Name           string `json:"name,omitempty"`
	Password       string `json:"password,omitempty"`
	ReconnectToken string `json:"reconnect_token,omitempty"`
	// JoinID is a random value the page picks for one press of Join and
	// repeats on every retry of it. When the reply to a join is lost with its
	// connection, the page holds no reconnect token; the retry then takes over
	// the session the lost join made instead of adding a second participant.
	// It is as secret as the token and never sent to anyone.
	JoinID               string   `json:"join_id,omitempty"`
	ParticipantID        string   `json:"participant_id,omitempty"`
	CameraParticipantIDs []string `json:"camera_participant_ids,omitempty"`
	CameraLayer          string   `json:"camera_layer,omitempty"`
	// CameraLayers overrides CameraLayer for the listed camera participants
	// (participant ID to low, medium, or high). It replaces the previous map
	// on every subscription message, so an omitted map clears the overrides.
	CameraLayers  map[string]string `json:"camera_layers,omitempty"`
	MediaStreamID string            `json:"media_stream_id,omitempty"`
	MediaTrackID  string            `json:"media_track_id,omitempty"`
	Error         string            `json:"error,omitempty"`
	// Code is a stable machine-readable identifier for selected errors.
	Code string `json:"code,omitempty"`
	// RequestType is set on an error to the type of the client message that
	// failed, so clients can tell which pending request the error answers.
	RequestType string `json:"request_type,omitempty"`
	// Replay marks a participant_joined that only tells a new joiner who is
	// already in the room (the roster replay at admission), as opposed to
	// someone arriving now. Clients announce only arrivals in chat.
	Replay bool `json:"replay,omitempty"`
	// ReconnectGraceMs marks a participant_left sent when a participant's
	// connection dropped and its seat is held for a resume: how long the
	// server holds it. Zero for a participant that has gone.
	ReconnectGraceMs int `json:"reconnect_grace_ms,omitempty"`
	// Reason qualifies an ice_restart request: empty for recovery, or one of
	// the ICERestartReason values for planned restarts.
	Reason             string               `json:"reason,omitempty"`
	Participant        *meeting.Participant `json:"participant,omitempty"`
	TargetID           string               `json:"target_id,omitempty"`
	SDP                string               `json:"sdp,omitempty"`
	Candidate          string               `json:"candidate,omitempty"`
	SDPMid             *string              `json:"sdp_mid,omitempty"`
	SDPMLineIndex      *uint16              `json:"sdp_mline_index,omitempty"`
	AudioEnabled       *bool                `json:"audio_enabled,omitempty"`
	VideoEnabled       *bool                `json:"video_enabled,omitempty"`
	VideoPaused        *bool                `json:"video_paused,omitempty"`
	VideoFacing        string               `json:"video_facing,omitempty"`
	HandRaised         *bool                `json:"hand_raised,omitempty"`
	HandOrder          int                  `json:"hand_order,omitempty"`
	HandVersion        int64                `json:"hand_version,omitempty"`
	MaxVideoBitrate    int                  `json:"max_video_bitrate,omitempty"`
	MaxVideoFPS        int                  `json:"max_video_fps,omitempty"`
	MaxAudioBitrate    int                  `json:"max_audio_bitrate,omitempty"`
	MaxVideoQuality    string               `json:"max_video_quality,omitempty"`
	ScreenShareEnabled *bool                `json:"screen_share_enabled,omitempty"`
	RetainChatHistory  *bool                `json:"retain_chat_history,omitempty"`
	// The camera and screen-share settings below travel in config_update.
	// The three defaults that may be zero (automatic) are pointers, so a
	// config_update always carries them and no other message does.
	DefaultVideoFPS      int    `json:"default_video_fps,omitempty"`
	DefaultAudioBitrate  int    `json:"default_audio_bitrate,omitempty"`
	MaxCameraQuality     string `json:"max_camera_quality,omitempty"`
	DefaultCameraQuality string `json:"default_camera_quality,omitempty"`
	DefaultVideoBitrate  *int   `json:"default_video_bitrate,omitempty"`
	MaxScreenFPS         int    `json:"max_screen_fps,omitempty"`
	DefaultScreenFPS     *int   `json:"default_screen_fps,omitempty"`
	MaxScreenBitrate     int    `json:"max_screen_bitrate,omitempty"`
	DefaultScreenBitrate *int   `json:"default_screen_bitrate,omitempty"`
	// VideoCodecs is the codecs the joining browser supports (in join) or the
	// codecs the server allows (in config_update). RoomVideoCodecs is the
	// subset every current participant can decode, which is what a publisher
	// may use right now.
	VideoCodecs       []string `json:"video_codecs,omitempty"`
	RoomVideoCodecs   []string `json:"room_video_codecs,omitempty"`
	DefaultVideoCodec string   `json:"default_video_codec,omitempty"`
	RTTMs             int      `json:"rtt_ms,omitempty"`
	PacketLoss10      int      `json:"packet_loss10,omitempty"`
	JitterMs          int      `json:"jitter_ms,omitempty"`
	// QueueDelayMs is, in downlink_quality, how long the receiver's download
	// holds the SFU's packets in a queue that does not empty.
	QueueDelayMs int `json:"queue_delay_ms,omitempty"`
	// ViewersOverloaded is the state viewers_overloaded reports.
	ViewersOverloaded bool `json:"viewers_overloaded,omitempty"`
	// ListenersOverloaded, in the same message, says that at least one
	// listener of the participant's microphone is on an overloaded download
	// (media.Router.SourcesWithListenersOverloaded).
	ListenersOverloaded bool `json:"listeners_overloaded,omitempty"`
	VideoKbps           int  `json:"video_kbps,omitempty"`
	AudioKbps           int  `json:"audio_kbps,omitempty"`
	// UplinkLoss10 and UplinkJitterMs are the sender's own uplink loss (tenths
	// of a percent) and jitter as the SFU's receiver reports describe them;
	// -1 when unknown. Reported in network_state. In source_quality,
	// UplinkLoss10 and AudioLoss10 are the share of the sender's camera and
	// audio packets the SFU did not forward (its own measurement, falling back
	// to the sender's report), and UplinkJitterMs is the sender's report.
	// AudioUplinkJitterMs is the same jitter for the sender's microphone
	// stream: a sender that pauses its camera on a bad uplink has no camera
	// report, but its audio still crosses the same queue.
	UplinkLoss10        int                `json:"uplink_loss10,omitempty"`
	UplinkJitterMs      int                `json:"uplink_jitter_ms,omitempty"`
	AudioUplinkJitterMs int                `json:"audio_uplink_jitter_ms,omitempty"`
	AudioLoss10         int                `json:"audio_loss10,omitempty"`
	ScreenShareActive   *bool              `json:"screen_share_active,omitempty"`
	ScreenShareOwner    string             `json:"screen_share_owner,omitempty"`
	ChatText            string             `json:"text,omitempty"`
	Emoji               string             `json:"emoji,omitempty"`
	ChatHistory         []ChatHistoryEntry `json:"chat_history,omitempty"`
	// Publish is what the participant uploads: sent in network_state by the
	// participant itself and relayed to the room in publish_stats.
	Publish *PublishStats `json:"publish,omitempty"`
	// Subscribed is a publish_stats_subscription's state.
	Subscribed *bool `json:"subscribed,omitempty"`

	// flush is an internal sentinel that is never serialized: the writer
	// goroutine closes it after every queued message before it has been
	// written, so senders can wait for the outbound queue to drain.
	flush chan struct{}

	// raw caches a pre-serialized form of the message so a broadcast to many
	// clients encodes it once instead of once per writer goroutine. It is
	// never serialized (unexported) and safe to share between writers because
	// WriteMessage copies the payload onto the wire before returning.
	raw []byte
}

// prepare serializes the message once so fan-out to many clients shares the
// encoded bytes instead of each writer goroutine re-marshaling the full
// struct. Safe to call on every broadcast: the second call is a no-op.
func (m *Message) prepare() {
	if m.raw == nil {
		m.raw, _ = json.Marshal(m)
	}
}

// appendDownlinkQuality appends the downlink_quality message for participantID
// to dst. The bytes are exactly what json.Marshal produces for
// Message{Version, Type, ParticipantID, PacketLoss10, JitterMs, QueueDelayMs}:
// version and type are always present, participant_id, packet_loss10,
// jitter_ms and queue_delay_ms are omitted when empty or zero, and fields
// appear in struct order. The tests compare against json.Marshal so the two
// cannot drift apart.
func appendDownlinkQuality(dst []byte, participantID string, packetLoss10, jitterMs, queueDelayMs int) []byte {
	dst = append(dst, `{"version":`...)
	dst = strconv.AppendInt(dst, ProtocolVersion, 10)
	dst = append(dst, `,"type":`...)
	dst = appendJSONString(dst, TypeDownlinkQuality)
	if participantID != "" {
		dst = append(dst, `,"participant_id":`...)
		dst = appendJSONString(dst, participantID)
	}
	if packetLoss10 != 0 {
		dst = append(dst, `,"packet_loss10":`...)
		dst = strconv.AppendInt(dst, int64(packetLoss10), 10)
	}
	if jitterMs != 0 {
		dst = append(dst, `,"jitter_ms":`...)
		dst = strconv.AppendInt(dst, int64(jitterMs), 10)
	}
	if queueDelayMs != 0 {
		dst = append(dst, `,"queue_delay_ms":`...)
		dst = strconv.AppendInt(dst, int64(queueDelayMs), 10)
	}
	return append(dst, '}')
}

// appendSourceQuality appends the source_quality message for participantID to
// dst. The bytes are exactly what json.Marshal produces for the Message that
// sourceQualityMessage builds: version and type are always present,
// participant_id, uplink_loss10, uplink_jitter_ms, audio_uplink_jitter_ms and
// audio_loss10 are omitted when empty or zero, and fields appear in struct
// order. The tests compare against json.Marshal so the two cannot drift apart.
func appendSourceQuality(dst []byte, participantID string, uplinkLoss10, uplinkJitterMs, audioUplinkJitterMs, audioLoss10 int) []byte {
	dst = append(dst, `{"version":`...)
	dst = strconv.AppendInt(dst, ProtocolVersion, 10)
	dst = append(dst, `,"type":`...)
	dst = appendJSONString(dst, TypeSourceQuality)
	if participantID != "" {
		dst = append(dst, `,"participant_id":`...)
		dst = appendJSONString(dst, participantID)
	}
	if uplinkLoss10 != 0 {
		dst = append(dst, `,"uplink_loss10":`...)
		dst = strconv.AppendInt(dst, int64(uplinkLoss10), 10)
	}
	if uplinkJitterMs != 0 {
		dst = append(dst, `,"uplink_jitter_ms":`...)
		dst = strconv.AppendInt(dst, int64(uplinkJitterMs), 10)
	}
	if audioUplinkJitterMs != 0 {
		dst = append(dst, `,"audio_uplink_jitter_ms":`...)
		dst = strconv.AppendInt(dst, int64(audioUplinkJitterMs), 10)
	}
	if audioLoss10 != 0 {
		dst = append(dst, `,"audio_loss10":`...)
		dst = strconv.AppendInt(dst, int64(audioLoss10), 10)
	}
	return append(dst, '}')
}

// appendJSONString appends s as a JSON string. Plain printable ASCII is copied
// as is; anything else (control bytes, quotes, backslashes, HTML characters,
// non-ASCII) takes the encoder's own path so the escaping matches json.Marshal.
func appendJSONString(dst []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			encoded, _ := json.Marshal(s)
			return append(dst, encoded...)
		}
	}
	dst = append(dst, '"')
	dst = append(dst, s...)
	return append(dst, '"')
}

func (m Message) Validate() error {
	if m.Version != ProtocolVersion {
		return fmt.Errorf("unsupported protocol version %d", m.Version)
	}
	if len(m.MediaStreamID) > 128 {
		return fmt.Errorf("media_stream_id is too long")
	}
	if len(m.MediaTrackID) > 128 {
		return fmt.Errorf("media_track_id is too long")
	}
	switch m.Type {
	case TypeJoin:
		if m.Name == "" {
			return fmt.Errorf("name is required")
		}
		if len(m.ReconnectToken) > 128 {
			return fmt.Errorf("reconnect_token is too long")
		}
		if m.JoinID != "" && (len(m.JoinID) < minJoinIDLength || len(m.JoinID) > 128) {
			return fmt.Errorf("join_id length is invalid")
		}
		if len(m.VideoCodecs) > maxVideoCodecClaims {
			return fmt.Errorf("video_codecs has too many entries")
		}
		for _, codec := range m.VideoCodecs {
			if len(codec) > maxVideoCodecNameLength {
				return fmt.Errorf("video_codecs entry is too long")
			}
		}
	case TypePing:
	case TypeLeave:
		if m.ParticipantID == "" {
			return fmt.Errorf("participant_id is required")
		}
	case TypeOffer, TypeAnswer:
		if m.SDP == "" {
			return fmt.Errorf("sdp is required")
		}
	case TypeCandidate:
		// Browsers signal end-of-candidates with an empty candidate string and
		// the associated media section. Keep rejecting messages with neither a
		// candidate nor an m-line selector.
		if m.Candidate == "" && m.SDPMid == nil && m.SDPMLineIndex == nil {
			return fmt.Errorf("candidate is required")
		}
	case TypeICERestart:
		switch m.Reason {
		case "", ICERestartReasonRotate, ICERestartReasonSwitch:
		default:
			return fmt.Errorf("ice_restart reason is invalid")
		}
	case TypeMediaState:
		if m.ParticipantID == "" || (m.AudioEnabled == nil && m.VideoEnabled == nil) {
			return fmt.Errorf("media state requires participant_id and a state")
		}
		switch m.VideoFacing {
		case "", VideoFacingUser, VideoFacingEnvironment:
		default:
			return fmt.Errorf("media state video_facing is invalid")
		}
	case TypeHandState:
		if m.ParticipantID == "" || m.HandRaised == nil {
			return fmt.Errorf("hand state requires participant_id and state")
		}
		if m.HandVersion < 0 {
			return fmt.Errorf("hand state version must not be negative")
		}
	case TypeNetworkState:
		if m.ParticipantID == "" {
			return fmt.Errorf("network state requires participant_id")
		}
		if m.RTTMs < -1 || m.PacketLoss10 < -1 || m.PacketLoss10 > 1000 ||
			m.JitterMs < -1 || m.VideoKbps < -1 || m.AudioKbps < -1 ||
			m.RTTMs > 120000 || m.JitterMs > 120000 ||
			m.VideoKbps > maxReportedVideoKbps || m.AudioKbps > maxReportedAudioKbps ||
			m.UplinkLoss10 < -1 || m.UplinkLoss10 > 1000 || m.UplinkJitterMs < -1 || m.UplinkJitterMs > 120000 ||
			m.AudioUplinkJitterMs < -1 || m.AudioUplinkJitterMs > 120000 {
			return fmt.Errorf("network state contains invalid values")
		}
		if err := m.Publish.validate(); err != nil {
			return err
		}
	case TypePublishStatsSubscription:
		if m.Subscribed == nil {
			return fmt.Errorf("publish stats subscription requires subscribed")
		}
	case TypeVideoSubscriptions:
		if m.CameraLayer != "" && m.CameraLayer != "low" && m.CameraLayer != "medium" && m.CameraLayer != "high" {
			return fmt.Errorf("camera_layer must be low, medium, or high")
		}
		if len(m.CameraParticipantIDs) > MaxCameraSubscriptions {
			return fmt.Errorf("too many camera subscriptions")
		}
		for _, participantID := range m.CameraParticipantIDs {
			if strings.TrimSpace(participantID) == "" || len(participantID) > 128 {
				return fmt.Errorf("camera subscription participant_id is invalid")
			}
		}
		// Overrides only make sense for listed cameras, so there are never more
		// of them than there are subscriptions.
		if len(m.CameraLayers) > MaxCameraLayerOverrides || len(m.CameraLayers) > len(m.CameraParticipantIDs) {
			return fmt.Errorf("too many camera layer overrides")
		}
		for participantID, layer := range m.CameraLayers {
			if strings.TrimSpace(participantID) == "" || len(participantID) > 128 {
				return fmt.Errorf("camera layer override participant_id is invalid")
			}
			if layer != "low" && layer != "medium" && layer != "high" {
				return fmt.Errorf("camera layer override must be low, medium, or high")
			}
		}
	case TypeScreenShare:
		if m.ParticipantID == "" || m.ScreenShareActive == nil {
			return fmt.Errorf("screen share requires participant_id and state")
		}
	case TypeChat:
		text := strings.TrimSpace(m.ChatText)
		if m.ParticipantID == "" || text == "" {
			return fmt.Errorf("chat message requires participant_id and text")
		}
		if utf8.RuneCountInString(text) > 500 {
			return fmt.Errorf("chat message is too long")
		}
	case TypeReaction:
		if m.ParticipantID == "" || m.Emoji == "" {
			return fmt.Errorf("reaction requires participant_id and emoji")
		}
		if _, ok := approvedReactionEmojis[m.Emoji]; !ok {
			return fmt.Errorf("unsupported reaction emoji")
		}
	default:
		return fmt.Errorf("unknown message type %q", m.Type)
	}
	return nil
}
