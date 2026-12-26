package signaling

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/media"
	"SlowMeet/internal/meeting"
	"SlowMeet/internal/metrics"
	"SlowMeet/internal/ratelimit"
	"SlowMeet/internal/webrtc"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	pion "github.com/pion/webrtc/v4"
)

const (
	// Browser SDP offers grow with media sections and ICE candidates. Keep a
	// bounded limit that accommodates renegotiation for screen sharing.
	maxSignalingMessageSize = 64 * 1024

	websocketPongWait   = 60 * time.Second
	websocketPingPeriod = (websocketPongWait * 9) / 10
	websocketWriteWait  = 10 * time.Second
	// compressedFrameMinBytes is the smallest outbound frame worth deflating.
	compressedFrameMinBytes = 1024
	// outboundQueueSize must hold the worst-case join replay (at the 100
	// participant cap: ack + chat history + roster + media states + source
	// quality + screen state ≈ 300 messages) with headroom for concurrent
	// room chatter. A People panel subscription adds one publish_stats per
	// participant, sent when the panel opens, not at join.
	outboundQueueSize = 512
	maxJoinAttempts   = 5
	// roomFullNoticeInterval bounds how often the room hears about refused
	// joins. A full room refuses every join, and each refusal from a fresh
	// socket costs an attacker nothing, so the notice is not repeated faster.
	roomFullNoticeInterval = 5 * time.Second
	chatRoomID             = "default"
	chatHistoryLimit       = 100
	chatHistoryTTL         = 30 * time.Minute
	reactionBurstLimit     = 6
	reactionBurstWindow    = 3 * time.Second

	// Chat fan-out is the most expensive room event (history entry, N-member
	// queue writes), so it is burst-limited per connection far above normal
	// typing but below a flood.
	chatBurstLimit  = 10
	chatBurstWindow = 10 * time.Second

	// The browser tries at most three ICE restarts during recovery. Allow twice
	// that budget per 30 seconds while bounding the expensive pion CreateOffer.
	iceRestartBurstLimit  = 6
	iceRestartBurstWindow = 30 * time.Second

	// The browser normally sends about two subscription updates per second;
	// leave burst headroom while bounding router and renegotiation work.
	videoSubscriptionsBurstLimit  = 30
	videoSubscriptionsBurstWindow = 10 * time.Second

	// Media, hand and screen-share state fan out to every member, so a
	// flooding client could fill the queues of the others until they are
	// disconnected. A rejected media_state is kept and applied once the window
	// reopens (see handleMediaState), since a dropped "camera resumed" would
	// leave viewers showing the peer paused.
	roomStateBurstLimit  = 20
	roomStateBurstWindow = 5 * time.Second

	// Network state is a periodic report (about once a second per client), so
	// it has its own budget rather than sharing the room-state one.
	networkStateBurstLimit  = 20
	networkStateBurstWindow = 5 * time.Second

	// A browser renegotiates only a few times per session; this bounds the
	// SetRemoteOffer and CreateAnswer work a flood of client offers can cause.
	offerBurstLimit  = 20
	offerBurstWindow = 10 * time.Second

	// maxPendingCandidates bounds the ICE candidates queued before a remote
	// description exists, so a misbehaving client cannot queue without bound.
	maxPendingCandidates = 512

	// maxRemoteCandidatesPerGeneration bounds the distinct remote candidates
	// given to the server's peer per ICE generation (one remote ICE username
	// fragment). Every route in counts: the a=candidate lines of an offer or
	// answer, the candidates queued before the description and the trickled
	// ones. An offer or answer that would go over the bound is refused
	// before it reaches pion; a queued candidate past it is dropped; a
	// trickled candidate past it gets an error to the client, with one log
	// line per generation. Duplicates are not counted: a browser's
	// renegotiation SDP repeats every candidate it has already trickled, and
	// the ICE agent counts after de-duplication too
	// (third_party/pion-ice remote_candidate_budget.go), so the two budgets
	// agree. A browser trickles about 10 to 30 per ICE generation even when
	// multi-homed, dual-stack and with three TURN transports. The page asks
	// for the "max-bundle" policy; a client on the default "balanced" one
	// gathers for the audio and the video section of its first offer and
	// can double that. The bound is the agent's own 100.
	maxRemoteCandidatesPerGeneration = 100

	// Failed meeting-password attempts are throttled per client IP to slow
	// down online guessing of the room password.
	joinPasswordFailuresPerMinute = 20
	joinPasswordFailureBurst      = 20
)

var chatHistoryExpiry = chatHistoryTTL

// iceFailureTeardownDelay gives a failed ICE connection a short grace period
// to recover (for example through a client-driven restart) before the
// signaling connection is torn down. A variable so tests can shorten it.
var iceFailureTeardownDelay = 5 * time.Second

// supersededPeerCloseDelay frees a superseded session's peer connection long
// after its reclaim, once any re-publish swap has settled. Closing earlier
// would error forward loops of publications the resume re-binds.
const supersededPeerCloseDelay = 10 * time.Second

type roomChatHistory struct {
	messages []ChatHistoryEntry
	expiry   *time.Timer
}

type client struct {
	conn           *websocket.Conn
	finished       chan struct{}
	outbound       chan outFrame
	writerDone     chan struct{}
	remoteIP       string
	participant    meeting.Participant
	participantID  string
	reconnectToken string
	joinID         string
	resumed        bool
	joined         bool
	// writeWait bounds each frame write; zero means websocketWriteWait (for
	// clients built outside ServeHTTP).
	writeWait time.Duration
	// announced records whether this participant's join was broadcast to the
	// room; only announced departures broadcast a left event. Written by the
	// connection's read loop and read by its cleanup path (same goroutine).
	announced bool
	// wantsPublishStats is whether this client's People panel is open, so it
	// is sent publish_stats (see setPublishStatsSubscription). Guarded by
	// Hub.mu.
	wantsPublishStats      bool
	intentionalLeave       bool
	joinAttempts           int
	admissionExpired       bool // guarded by Hub.mu
	peer                   *webrtc.Peer
	negotiationMu          sync.Mutex
	negotiationReady       bool
	remoteDescription      bool
	iceFailureTimer        *time.Timer // guarded by negotiationMu
	signalingEnded         bool        // guarded by negotiationMu; see endICEFailureTeardown
	pendingCandidates      []queuedICECandidate
	pendingLocalCandidates []queuedICECandidate
	offerInFlight          bool
	offerICERestart        bool
	pendingOffer           bool
	pendingICERestart      bool
	// remoteCandidates counts the distinct remote candidates applied to the
	// peer in the current remote ICE generation, and remoteCandidateSeen
	// holds their keys (see remoteCandidateKey). remoteLimitLogged records
	// that the limit was already logged for this generation. remoteICEUfrag
	// names that generation. All are guarded by negotiationMu.
	remoteCandidates    int
	remoteCandidateSeen map[string]struct{}
	remoteLimitLogged   bool
	remoteICEUfrag      string
	// restartKeyFrameWanted records that an in-flight or queued offer needs
	// the usual post-answer keyframe requests even though it is an ICE
	// restart: a recovery or method-switch restart, or a rotation restart
	// merged with a queued renegotiation. A pure relay rotation loses no
	// media (the previous ICE pair stays up until the new one is selected),
	// so forcing keyframes for it would only cost bitrate. Guarded by
	// negotiationMu.
	restartKeyFrameWanted bool
	// downlinkSentAt, downlinkSentLoss10, downlinkSentJitterMs and
	// downlinkSentQueueMs are the last downlink_quality sent to this
	// connection (guarded by Hub.mu). They live on the connection, so a
	// resumed participant starts fresh.
	downlinkSentAt       time.Time
	downlinkSentLoss10   int
	downlinkSentJitterMs int
	downlinkSentQueueMs  int
	// viewersOverloadedSent and viewersOverloadedSentAt are the last
	// viewers_overloaded sent to this connection (guarded by Hub.mu).
	viewersOverloadedSent   overloadState
	viewersOverloadedSentAt time.Time
	// opusDTX marks the SDP sent to this client so its browser sends
	// discontinuous Opus; set once at join, before any description is sent.
	opusDTX bool
	// videoCodecs is the normalized list of video codecs this browser said it
	// supports when it joined (see normalizeVideoCodecClaim).
	videoCodecs []string
	// plannedRestart is set while a browser-requested rotate/switch restart
	// is in progress; it only lowers the log level of the resulting ICE state
	// transitions.
	plannedRestart atomic.Bool
	// pathRotation is set while a browser-requested relay rotation waits for
	// its new candidate pair; it only lowers the log level of the resulting
	// webrtc_path line (see icePathLog). It is separate from plannedRestart
	// because pion reports the state and the selected pair on two goroutines
	// (third_party/pion-ice agent.go, setSelectedPair), so the connected
	// state may clear plannedRestart before the pair handler runs. A
	// selection that only swaps in the signaled candidate for a prflx remote
	// leaves it set (see icePathLog.selected).
	pathRotation                  atomic.Bool
	activeScreenMediaStreamID     string
	activeScreenMediaTrackID      string
	reactionWindowStart           time.Time
	reactionCount                 int
	chatWindowStart               time.Time
	chatCount                     int
	iceRestartWindowStart         time.Time
	iceRestartCount               int
	videoSubscriptionsWindowStart time.Time
	videoSubscriptionsCount       int
	roomStateWindowStart          time.Time
	roomStateCount                int
	networkStateWindowStart       time.Time
	networkStateCount             int
	offerWindowStart              time.Time
	offerCount                    int
	// deferMu guards the rate counters above for the room-state and
	// subscription budgets, and the deferred updates below. A timer retries a
	// deferred update on its own goroutine, so both paths take deferMu, and
	// an apply runs under it so a deferred update never overtakes a newer one.
	deferMu     sync.Mutex
	deferClosed bool // guarded by deferMu; set when the connection ends
	// videoSubsDeferred and mediaStateDeferred are the latest updates a rate
	// limit rejected (guarded by deferMu). A newer accepted update clears them.
	videoSubsDeferred  *deferredUpdate
	mediaStateDeferred *deferredUpdate
}

// deferredUpdate is a room or subscription update a rate limit rejected. Only
// the latest one is kept; its timer retries once the budget window reopens.
type deferredUpdate struct {
	msg   Message
	timer *time.Timer
}

type offerPeer interface {
	CreateOffer(iceRestart bool) (string, error)
}

type answerCandidatePeer interface {
	SetRemoteAnswer(sdp string) error
	AddICECandidate(candidate string, mid *string, mlineIndex *uint16) error
}

type candidatePeer interface {
	AddICECandidate(candidate string, mid *string, mlineIndex *uint16) error
}

// queuedICECandidate holds the only fields of a candidate Message that are
// needed once it is queued: applying it to a peer, or rebuilding the
// candidate message to send. The queues hold many of these, so the rest of
// the Message is not kept.
type queuedICECandidate struct {
	candidate     string
	sdpMid        *string
	sdpMLineIndex *uint16
}

type pendingReconnect struct {
	participant meeting.Participant
	token       string
	client      *client
	timer       *time.Timer
}

type Hub struct {
	Meeting  *meeting.Meeting
	Config   *config.Store
	Logger   *slog.Logger
	Upgrader websocket.Upgrader

	// passwordLimiter throttles failed meeting-password attempts per client IP.
	passwordLimiter *ratelimit.Limiter

	mu          sync.RWMutex
	clients     map[*client]struct{}
	roomMembers map[*client]struct{}
	router      *media.Router
	pending     map[string]*pendingReconnect
	// lastRoomFullNotice is when the room last heard that a join was refused
	// for capacity; see broadcastRoomFull.
	lastRoomFullNotice time.Time
	// announced holds the participant IDs the room currently knows as
	// present: added when admit broadcasts participant_joined, removed just
	// before participant_left goes out. The roster replay lists exactly these,
	// so a joiner never hears about a peer both from the replay and from that
	// peer's own announcement (B5). A takeover keeps its ID throughout.
	announced    map[string]struct{}
	activeTokens map[string]*client
	mediaStates  map[string]Message
	// videoCodecClaims is each participant's supported video codecs, kept from
	// admission until the participant leaves (so through a reconnect grace
	// window); roomVideoCodecs is the last list the room was told.
	videoCodecClaims map[string][]string
	roomVideoCodecs  []string
	// sourceQuality is each participant's last reported uplink loss and
	// jitter, relayed to the room as source_quality (see noteSourceQuality).
	sourceQuality map[string]*sourceQualityState
	// publishStats is what the room was last told each participant uploads
	// (see notePublishStats).
	publishStats map[string]*publishStatsState
	// sourceQualityRefresh re-relays the SFU's own measurements on the hub's
	// clock (refreshSourceQuality). It is created once, lazily, and re-armed
	// with Reset; sourceQualityRefreshArmed says whether a tick is pending.
	sourceQualityRefresh      *time.Timer
	sourceQualityRefreshArmed bool
	// refreshSourceQualityFn is h.refreshSourceQuality, bound once in NewHub so
	// each re-arm does not allocate a method value.
	refreshSourceQualityFn func()
	// forwardQualityForTest replaces the router's measurements in tests.
	forwardQualityForTest func(participantID string) (audioLoss10, videoLoss10, audioJitterMs, videoJitterMs int)
	// downlinkQualityForTest replaces the router's downlink measurement in
	// tests.
	downlinkQualityForTest func(participantID string) (loss10, jitterMs, queueMs int)
	// viewersOverloadedForTest replaces the router's
	// SourcesWithViewersOverloaded in tests.
	viewersOverloadedForTest func() map[string]bool
	// listenersOverloadedForTest does the same for
	// SourcesWithListenersOverloaded.
	listenersOverloadedForTest func() map[string]bool
	// setVideoSubscriptionsForTest replaces the router call for a
	// subscription update, so tests can see which update was applied.
	setVideoSubscriptionsForTest func(receiverID string, cameraParticipantIDs []string, cameraLayer string, cameraLayers map[string]string)
	metrics                      *metrics.Metrics
	screenSharer                 *client
	chatHistory                  map[string]*roomChatHistory
	closed                       bool
	pendingConnections           int
	maxPendingConnections        int
	joinTimeout                  time.Duration
	// Liveness and resume timings. NewHub sets them from the package
	// constants; tests shorten them on a hub before serving it.
	pongWait             time.Duration
	pingPeriod           time.Duration
	writeWait            time.Duration
	supersededCloseDelay time.Duration
}

func videoMediaStateBecameActive(previous, current Message) bool {
	if previous.VideoEnabled == nil || current.VideoEnabled == nil {
		return false
	}

	active := func(state Message) bool {
		return state.VideoEnabled != nil && *state.VideoEnabled &&
			(state.VideoPaused == nil || !*state.VideoPaused)
	}
	return !active(previous) && active(current)
}

func (h *Hub) ActiveParticipants() int {
	return h.Meeting.Count()
}

func (h *Hub) Metrics() *metrics.Metrics {
	return h.metrics
}

func (h *Hub) AudioDrops() metrics.AudioDropSnapshot {
	return h.router.AudioDrops()
}

func (h *Hub) RTCPRelay() metrics.RTCPRelaySnapshot {
	return h.router.RTCPRelay()
}

// NackResends reports, for /metrics, the packets the NACK responders were
// asked for and held: resent, skipped as a repeat within a round trip, or
// refused by the resend limiter.
func (h *Hub) NackResends() webrtc.NackResendCounts {
	return webrtc.NackResendTotals()
}

// VideoCodecs reports the media router's video codec state for /metrics.
func (h *Hub) VideoCodecs() media.VideoCodecStats {
	return h.router.VideoCodecs()
}

// VideoDrops reports the video the media router did not pass on, by cause.
func (h *Hub) VideoDrops() metrics.VideoDropSnapshot {
	return h.router.VideoDrops()
}

func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	if h.sourceQualityRefresh != nil {
		h.sourceQualityRefresh.Stop()
		h.sourceQualityRefresh = nil
	}
	h.sourceQualityRefreshArmed = false
	for _, history := range h.chatHistory {
		if history.expiry != nil {
			history.expiry.Stop()
		}
	}
	h.chatHistory = make(map[string]*roomChatHistory)
	h.mediaStates = make(map[string]Message)
	pending := make([]*pendingReconnect, 0, len(h.pending))
	for token, reconnect := range h.pending {
		delete(h.pending, token)
		pending = append(pending, reconnect)
	}
	h.mu.Unlock()
	for _, reconnect := range pending {
		if reconnect.timer != nil {
			reconnect.timer.Stop()
		}
		// The grace window deferred this client's media teardown; shutdown
		// must release it, or the peer connections and forward goroutines
		// outlive the hub.
		if reconnect.client != nil {
			h.teardownClientMedia(reconnect.client)
		}
		_ = h.Meeting.Leave(reconnect.participant.ID)
	}
	h.mu.RLock()
	connections := make([]*websocket.Conn, 0, len(h.clients))
	for client := range h.clients {
		connections = append(connections, client.conn)
	}
	h.mu.RUnlock()
	for _, conn := range connections {
		_ = conn.Close()
	}
}

func (h *Hub) BroadcastConfig(cfg config.Config) {
	screenShareEnabled := cfg.EnableScreenShare
	retainChatHistory := cfg.RetainChatHistory
	// Zero means automatic for these three, so they are sent by pointer to
	// keep the zero in the message.
	defaultVideoBitrate := cfg.DefaultVideoBitrate
	defaultScreenFPS := cfg.DefaultScreenFPS
	defaultScreenBitrate := cfg.DefaultScreenBitrate
	videoCodecs := cfg.EffectiveVideoCodecs()
	releasedScreenShare := false
	releasedScreenSharerID := ""
	h.mu.Lock()
	if !cfg.EnableScreenShare && h.screenSharer != nil {
		releasedScreenSharerID = h.screenSharer.participant.ID
		h.screenSharer.activeScreenMediaStreamID = ""
		h.screenSharer.activeScreenMediaTrackID = ""
		h.screenSharer = nil
		releasedScreenShare = true
	}
	// Publishers hear the new room list before the router starts refusing a
	// codec the administrator just removed, so they switch first.
	h.updateRoomVideoCodecsLocked(videoCodecs, nil)
	h.mu.Unlock()
	h.router.SetAllowedVideoCodecs(videoCodecs)
	h.router.SetLimits(media.Limits{
		MaxAudioBitrate: cfg.MaxAudioBitrate,
		MaxVideoBitrate: cfg.MaxVideoBitrate,
		MaxVideoFPS:     cfg.MaxVideoFPS,
	})
	if releasedScreenSharerID != "" {
		h.router.SetPublicationActive(releasedScreenSharerID, media.SourceRoleScreen, false)
	}
	h.broadcast(Message{
		Version: ProtocolVersion, Type: TypeConfigUpdate,
		MaxVideoBitrate: cfg.MaxVideoBitrate, MaxVideoFPS: cfg.MaxVideoFPS,
		MaxAudioBitrate: cfg.MaxAudioBitrate, MaxVideoQuality: cfg.EffectiveMaxVideoQuality(),
		ScreenShareEnabled: &screenShareEnabled,
		RetainChatHistory:  &retainChatHistory,
		VideoCodecs:        videoCodecs,
		DefaultVideoCodec:  cfg.EffectiveDefaultVideoCodec(),

		DefaultVideoFPS: cfg.DefaultVideoFPS, DefaultAudioBitrate: cfg.DefaultAudioBitrate,
		MaxCameraQuality: cfg.MaxCameraQuality, DefaultCameraQuality: cfg.DefaultCameraQuality,
		DefaultVideoBitrate: &defaultVideoBitrate,
		MaxScreenFPS:        cfg.MaxScreenFPS, DefaultScreenFPS: &defaultScreenFPS,
		MaxScreenBitrate: cfg.MaxScreenBitrate, DefaultScreenBitrate: &defaultScreenBitrate,
	})
	if !cfg.RetainChatHistory {
		h.clearChatHistory()
	}
	if releasedScreenShare {
		h.broadcast(h.screenShareMessage(false, ""))
	}
}

func NewHub(m *meeting.Meeting, cfg *config.Store, logger *slog.Logger) *Hub {
	snapshot := cfg.Snapshot()
	h := &Hub{
		Meeting: m, Config: cfg, Logger: logger,
		maxPendingConnections: 128,
		joinTimeout:           15 * time.Second,
		pongWait:              websocketPongWait,
		pingPeriod:            websocketPingPeriod,
		writeWait:             websocketWriteWait,
		supersededCloseDelay:  supersededPeerCloseDelay,
		passwordLimiter:       ratelimit.New(joinPasswordFailuresPerMinute, joinPasswordFailureBurst),
		// permessage-deflate: SDP offers and answers are 5-25 KB of highly
		// repetitive text, and the rotating TURN methods exchange a pair every
		// TURN_TCP_ROTATE_SECONDS per participant. Compressed they are about a
		// tenth of that, which matters on the slow links this app targets.
		Upgrader:      websocket.Upgrader{CheckOrigin: sameOrigin, EnableCompression: true},
		clients:       make(map[*client]struct{}),
		roomMembers:   make(map[*client]struct{}),
		pending:       make(map[string]*pendingReconnect),
		announced:     make(map[string]struct{}),
		activeTokens:  make(map[string]*client),
		mediaStates:   make(map[string]Message),
		sourceQuality: make(map[string]*sourceQualityState),
		publishStats:  make(map[string]*publishStatsState),
		chatHistory:   make(map[string]*roomChatHistory),
		metrics:       &metrics.Metrics{},
		router: media.NewRouter(media.Limits{
			MaxAudioBitrate: snapshot.MaxAudioBitrate,
			MaxVideoBitrate: snapshot.MaxVideoBitrate,
			MaxVideoFPS:     snapshot.MaxVideoFPS,
		}),
	}
	h.refreshSourceQualityFn = h.refreshSourceQuality
	return h
}

func (h *Hub) clearChatHistory() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, history := range h.chatHistory {
		if history.expiry != nil {
			history.expiry.Stop()
		}
	}
	h.chatHistory = make(map[string]*roomChatHistory)
}

func (h *Hub) cancelChatHistoryExpiry(roomID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if history := h.chatHistory[roomID]; history != nil && history.expiry != nil {
		history.expiry.Stop()
		history.expiry = nil
	}
}

func (h *Hub) chatHistorySnapshot(roomID string) []ChatHistoryEntry {
	if !h.Config.Current().RetainChatHistory {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.chatHistorySnapshotLocked(roomID)
}

// chatHistorySnapshotLocked copies the room chat history. The caller must
// hold h.mu (at least for reading).
func (h *Hub) chatHistorySnapshotLocked(roomID string) []ChatHistoryEntry {
	history := h.chatHistory[roomID]
	if history == nil || len(history.messages) == 0 {
		return nil
	}
	return append([]ChatHistoryEntry(nil), history.messages...)
}

func (h *Hub) recordChatMessage(roomID string, entry ChatHistoryEntry) {
	if !h.Config.Current().RetainChatHistory {
		return
	}
	h.mu.Lock()
	h.recordChatMessageLocked(roomID, entry)
	h.mu.Unlock()
}

// recordChatMessageLocked appends the entry to the room history. The caller
// must hold h.mu and is responsible for the RetainChatHistory check.
func (h *Hub) recordChatMessageLocked(roomID string, entry ChatHistoryEntry) {
	history := h.chatHistory[roomID]
	if history == nil {
		history = &roomChatHistory{}
		h.chatHistory[roomID] = history
	}
	if history.expiry != nil {
		history.expiry.Stop()
		history.expiry = nil
	}
	history.messages = append(history.messages, entry)
	if len(history.messages) > chatHistoryLimit {
		history.messages = history.messages[len(history.messages)-chatHistoryLimit:]
	}
}

// recordAndBroadcastChat records a chat message and fans it out as one atomic
// step. Admission snapshots the chat replay under the same lock, so a client
// admitted concurrently sees a given message either in its replay or as a
// live broadcast — never neither and never both.
func (h *Hub) recordAndBroadcastChat(c *client, msg Message, entry *ChatHistoryEntry) {
	msg.prepare()
	h.mu.Lock()
	if entry != nil {
		h.recordChatMessageLocked(chatRoomID, *entry)
	}
	for member := range h.roomMembers {
		if member != c {
			_ = member.writePrepared(&msg)
		}
	}
	h.mu.Unlock()
}

func (h *Hub) scheduleChatHistoryExpiry(roomID string) {
	if !h.Config.Current().RetainChatHistory || h.Meeting.Count() != 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	history := h.chatHistory[roomID]
	if history == nil {
		return
	}
	if history.expiry != nil {
		history.expiry.Stop()
	}
	history.expiry = time.AfterFunc(chatHistoryExpiry, func() {
		h.expireChatHistory(roomID, history, 0)
	})
}

// expireChatHistory deletes the room's history once the room has stayed empty
// for the full TTL. If the room refilled before the timer fired — or refills
// while it is firing — the deletion is postponed by re-arming instead, so
// history survives for the occupants and is still cleaned when the room
// empties again.
func (h *Hub) expireChatHistory(roomID string, history *roomChatHistory, depth int) {
	if depth > 8 {
		// The room keeps refilling; leave the history for the next explicit
		// schedule/close event rather than looping indefinitely.
		return
	}
	// The occupancy check and the delete share one hold of h.mu. A join can
	// land only before or after that hold, so it cannot slip between the check
	// and the delete and find its history gone.
	h.mu.Lock()
	defer h.mu.Unlock()
	current := h.chatHistory[roomID]
	if current != history {
		return
	}
	if h.Meeting.Count() != 0 {
		current.expiry = time.AfterFunc(chatHistoryExpiry, func() {
			h.expireChatHistory(roomID, history, depth+1)
		})
		return
	}
	delete(h.chatHistory, roomID)
}

func (h *Hub) disconnect(c *client) {
	// Pending media and subscription updates must not outlive the connection:
	// a retry after the room dropped the participant would announce it again.
	c.cancelDeferred()
	if c.participant.ID == "" {
		return
	}

	h.mu.Lock()
	superseded := c.reconnectToken != "" && h.activeTokens[c.reconnectToken] != c
	timeout := h.Config.Current().ReconnectTimeout
	// The reconnect grace window defers media teardown: publications and the
	// peer connection stay alive so a resumed client re-binds its streams
	// through publication swap — no renegotiation for the rest of the room —
	// instead of every network blip costing an unsubscribe, republish, and
	// renegotiation cycle on weak connections.
	graceEligible := !superseded && !c.intentionalLeave && !h.closed &&
		c.reconnectToken != "" && (c.joined || c.resumed) && timeout > 0
	// Without a grace window no resume can follow, so the token is released
	// now. With one, the active mapping stays until the pending entry replaces
	// it under the same lock, so a rejoin never finds the token in neither map.
	if c.reconnectToken != "" && !superseded && !graceEligible {
		delete(h.activeTokens, c.reconnectToken)
	}
	h.mu.Unlock()

	// A superseded client's media belongs to the takeover now: reclaim already
	// scheduled its peer to close after supersededCloseDelay so the new
	// connection can re-bind the publications by swap, and unregistering here
	// would drop the participant the new connection is about to register.
	if !graceEligible && !superseded {
		h.teardownClientMedia(c)
	}
	if graceEligible {
		// The browser closes its old peer connection when it reconnects, so
		// the participant's media ends within seconds; keep its publications
		// for the resume to swap into instead of letting the end of media
		// remove them. Grace expiry unregisters the participant and drops them.
		h.router.HoldPublications(c.participant.ID)
	}

	if c.joined {
		h.metrics.PeerLeft()
	}
	h.releaseScreenShare(c)

	h.mu.Lock()
	// A rejoin that reclaimed this token during teardown took it over while
	// the client was still active, so that connection owns the participant now.
	if superseded || (graceEligible && h.activeTokens[c.reconnectToken] != c) {
		h.mu.Unlock()
		return
	}
	if c.reconnectToken != "" {
		delete(h.activeTokens, c.reconnectToken)
	}
	if c.intentionalLeave || h.closed || c.reconnectToken == "" || (!c.joined && !c.resumed) {
		h.mu.Unlock()
		h.removeClientParticipant(c)
		return
	}
	if timeout == 0 {
		// An explicitly zero reconnect timeout means no grace period: the
		// participant leaves the meeting immediately instead of waiting for a
		// reconnect.
		h.mu.Unlock()
		h.removeClientParticipant(c)
		h.Logger.Info("participant_disconnected", "participant_id", c.participant.ID, "name", c.participant.Name)
		return
	}
	pending := &pendingReconnect{
		participant: c.participant,
		token:       c.reconnectToken,
		client:      c,
	}
	h.pending[c.reconnectToken] = pending
	delete(h.announced, c.participant.ID)
	// The left event goes to the room as it stands under this same hold. A
	// member admitted during teardown was replayed this participant (still
	// announced then), so it must hear the departure too.
	clients := make([]*client, 0, len(h.roomMembers))
	for client := range h.roomMembers {
		if client.participant.ID != "" && client.participant.ID != c.participant.ID {
			clients = append(clients, client)
		}
	}
	h.mu.Unlock()

	// Marked as a held seat, so the room can show the participant as
	// reconnecting instead of removing its tile before a resume can arrive.
	left := Message{
		Version: ProtocolVersion, Type: TypeLeft, Participant: &c.participant,
		ReconnectGraceMs: int(timeout / time.Millisecond),
	}
	left.prepare()
	for _, client := range clients {
		_ = client.writePrepared(&left)
	}
	h.mu.Lock()
	if h.pending[c.reconnectToken] == pending {
		pending.timer = time.AfterFunc(timeout, func() {
			h.mu.Lock()
			current, exists := h.pending[c.reconnectToken]
			if exists && current == pending {
				delete(h.pending, c.reconnectToken)
			}
			h.mu.Unlock()
			if exists && current == pending {
				// The grace window lapsed without a resume: release the media
				// that was kept alive for it, then free the meeting slot.
				h.teardownClientMedia(c)
				_, changed := h.Meeting.LeaveWithHandChanges(c.participant.ID)
				h.broadcastHandChanges(changed)
				h.forgetMediaState(c.participant.ID)
				h.scheduleChatHistoryExpiry(chatRoomID)
				h.Logger.Info("participant_reconnect_expired", "participant_id", c.participant.ID)
			}
		})
	}
	h.mu.Unlock()
	h.Logger.Info("participant_disconnected", "participant_id", c.participant.ID, "name", c.participant.Name)
}

// teardownClientMedia releases a client's media plane: publications and
// receivers' subscriptions, then the peer connection. On the reconnect-grace
// path it runs when the window expires instead of at drop time.
func (h *Hub) teardownClientMedia(c *client) {
	h.router.Unregister(c.participant.ID)
	if c.peer != nil {
		_ = c.peer.Close()
	}
}

func (h *Hub) screenShareMessage(active bool, owner string) Message {
	return Message{
		Version: ProtocolVersion, Type: TypeScreenState,
		ParticipantID: owner, ScreenShareOwner: owner,
		ScreenShareActive: &active,
	}
}

func (h *Hub) requestScreenShare(c *client, active bool, mediaIDs ...string) error {
	mediaStreamID := ""
	mediaTrackID := ""
	if len(mediaIDs) > 0 {
		mediaStreamID = mediaIDs[0]
	}
	if len(mediaIDs) > 1 {
		mediaTrackID = mediaIDs[1]
	}
	if active && !h.Config.Current().EnableScreenShare {
		return fmt.Errorf("screen sharing is disabled")
	}
	h.mu.Lock()
	previousOwner := ""
	if h.screenSharer != nil {
		previousOwner = h.screenSharer.participant.ID
	}
	if active {
		if h.screenSharer != nil && h.screenSharer != c {
			h.mu.Unlock()
			return fmt.Errorf("screen sharing is already active")
		}
		h.screenSharer = c
		c.activeScreenMediaStreamID = mediaStreamID
		c.activeScreenMediaTrackID = mediaTrackID
	} else if h.screenSharer == c {
		h.screenSharer = nil
		c.activeScreenMediaStreamID = ""
		c.activeScreenMediaTrackID = ""
	}
	owner := ""
	if h.screenSharer != nil {
		owner = h.screenSharer.participant.ID
	}
	h.mu.Unlock()
	// Keep the screen publication registered while paused. The browser reuses
	// its sender/transceiver across stop and re-share, so Pion does not emit a
	// second OnTrack event for the same remote track.
	h.router.SetPublicationActive(c.participant.ID, media.SourceRoleScreen, active)
	// Re-asserting an unchanged state (a duplicate start, or a stop from a
	// non-sharer) must not re-fan-out the same broadcast.
	if owner != previousOwner {
		h.broadcast(h.screenShareMessage(owner != "", owner))
	}
	return nil
}

func (h *Hub) screenShareStreamID(c *client) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.screenSharer != c {
		return ""
	}
	return c.activeScreenMediaStreamID
}

func (h *Hub) screenShareTrackID(c *client) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.screenSharer != c {
		return ""
	}
	return c.activeScreenMediaTrackID
}

func (h *Hub) releaseScreenShare(c *client) {
	h.mu.Lock()
	if h.screenSharer != c {
		h.mu.Unlock()
		return
	}
	h.screenSharer = nil
	c.activeScreenMediaStreamID = ""
	c.activeScreenMediaTrackID = ""
	h.mu.Unlock()
	h.router.Unpublish(c.participant.ID, media.SourceRoleScreen)
	active := false
	h.broadcast(h.screenShareMessage(active, ""))
}

// tokenForJoinID returns the reconnect token of the session an earlier try of
// the same join made, or "". A join is rare and a room small, so it looks
// through the sessions instead of keeping another index in step with them.
func (h *Hub) tokenForJoinID(joinID string) string {
	if joinID == "" {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for token, active := range h.activeTokens {
		if active.joinID == joinID {
			return token
		}
	}
	for token, reconnect := range h.pending {
		if reconnect.client != nil && reconnect.client.joinID == joinID {
			return token
		}
	}
	return ""
}

func (h *Hub) reclaim(c *client, token string) (meeting.Participant, bool, bool) {
	if token == "" {
		return meeting.Participant{}, false, false
	}
	h.mu.Lock()
	var previous *client
	var pending *pendingReconnect
	activeTakeover := false
	if reconnect, exists := h.pending[token]; exists {
		delete(h.pending, token)
		if reconnect.timer != nil {
			reconnect.timer.Stop()
		}
		pending = reconnect
		previous = reconnect.client
	} else if active := h.activeTokens[token]; active != nil {
		previous = active
		activeTakeover = true
	} else {
		h.mu.Unlock()
		return meeting.Participant{}, false, false
	}
	// c.participant and c.participantID are read by other goroutines (for
	// example disconnect snapshotting clients under h.mu), so they must be
	// written while h.mu is held.
	if pending != nil {
		c.participantID = pending.participant.ID
		c.participant = pending.participant
	} else {
		c.participantID = previous.participantID
		c.participant = previous.participant
	}
	// The raised-hand queue moves while a participant is away (a departure
	// renumbers the rest, and the client's own copy is not refreshed then), so
	// the copy taken at disconnect can be stale. The meeting's record is
	// canonical and is what the resume acknowledgement and participant_joined carry.
	if current, ok := h.Meeting.Get(c.participant.ID); ok {
		c.participant = current
	}
	c.reconnectToken = token
	c.resumed = true
	h.activeTokens[token] = c
	h.mu.Unlock()

	if previous != nil {
		if previous.conn != nil {
			_ = previous.conn.Close()
		}
		// previous.peer is written by the previous connection's own join flow
		// (NewPeer), which may still be running when an active takeover starts.
		// Its goroutine closes finished only after it has returned, so the
		// field is read after that, never concurrently with the write.
		if previous.finished != nil {
			<-previous.finished
		}
		if previous.peer != nil {
			// Closing the superseded peer right away would error the forward
			// loops of the publications this resume is about to re-bind via
			// swap, tearing down media and dragging the room through a full
			// renegotiation. Free it once the resume has settled instead; if
			// the client never re-publishes, the dead publications are
			// cleaned up by that close.
			previousPeer := previous.peer
			time.AfterFunc(h.supersededCloseDelay, func() { _ = previousPeer.Close() })
		}
	}
	return c.participant, true, activeTakeover
}

func (h *Hub) removeParticipant(participant meeting.Participant) {
	h.forgetMediaState(participant.ID)
	// Unannounce before the broadcast: a joiner admitted in between then gets
	// neither the replay nor the left event, instead of a replayed ghost.
	h.mu.Lock()
	delete(h.announced, participant.ID)
	h.mu.Unlock()
	if left, changed := h.Meeting.LeaveWithHandChanges(participant.ID); left {
		h.broadcast(Message{Version: ProtocolVersion, Type: TypeLeft, Participant: &participant})
		h.broadcastHandChanges(changed)
		h.scheduleChatHistoryExpiry(chatRoomID)
		h.Logger.Info("participant_left", "participant_id", participant.ID, "name", participant.Name)
	}
}

// broadcastHandChanges announces raised-hand queue positions that a departure
// renumbered, and refreshes the cached participant of each affected client
// (the same update the hand_state handler applies to its own sender).
func (h *Hub) broadcastHandChanges(changed []meeting.Participant) {
	if len(changed) == 0 {
		return
	}
	byID := make(map[string]meeting.Participant, len(changed))
	for _, participant := range changed {
		byID[participant.ID] = participant
	}
	h.mu.Lock()
	for c := range h.clients {
		if participant, ok := byID[c.participant.ID]; ok {
			c.participant = participant
		}
	}
	h.mu.Unlock()
	for _, participant := range changed {
		raised := participant.RaisedHand
		h.broadcast(Message{
			Version: ProtocolVersion, Type: TypeHandState,
			ParticipantID: participant.ID, HandRaised: &raised,
			HandOrder: participant.HandOrder, HandVersion: participant.HandVersion,
		})
	}
}

// removeClientParticipant releases a disconnected client's meeting slot. A
// client whose join failed before the room was told about it never produced a
// join event, so its departure must not broadcast a phantom left event either.
// A takeover that fails before its own admission still inherits the room's
// knowledge of the participant: the superseded connection announced it and
// never broadcast a departure, so h.announced decides, not just c.announced.
func (h *Hub) removeClientParticipant(c *client) {
	h.mu.RLock()
	_, roomKnows := h.announced[c.participant.ID]
	h.mu.RUnlock()
	if !c.announced && !roomKnows {
		h.forgetMediaState(c.participant.ID)
		_, changed := h.Meeting.LeaveWithHandChanges(c.participant.ID)
		h.broadcastHandChanges(changed)
		// The join that cancelled chat history expiry may have failed here;
		// re-arm it so an emptied room still gets its history expired.
		h.scheduleChatHistoryExpiry(chatRoomID)
		return
	}
	h.removeParticipant(c.participant)
}

func (h *Hub) forgetMediaState(participantID string) {
	h.mu.Lock()
	delete(h.mediaStates, participantID)
	delete(h.sourceQuality, participantID)
	delete(h.publishStats, participantID)
	if _, claimed := h.videoCodecClaims[participantID]; claimed {
		delete(h.videoCodecClaims, participantID)
		h.updateRoomVideoCodecsLocked(h.allowedVideoCodecs(), nil)
	}
	h.mu.Unlock()
}

// sourceQualityState is one participant's reported uplink, and what the room
// was last told about it.
type sourceQualityState struct {
	// client is the participant's current connection (it changes on resume).
	client *client
	// The participant's own last report, the fallback for any value the SFU
	// has not measured.
	reportedLoss10, reportedJitterMs, reportedAudioJitterMs      int
	reportedAt                                                   time.Time
	sentLoss10, sentAudioLoss10, sentJitterMs, sentAudioJitterMs int
	sentAt                                                       time.Time
}

const (
	// sourceQualityMinInterval bounds how often one participant's uplink is
	// relayed to the room; sourceQualityLossStep (tenths of a percent) and
	// sourceQualityJitterStepMs are the smallest changes worth relaying.
	sourceQualityMinInterval  = time.Second
	sourceQualityLossStep     = 10
	sourceQualityJitterStepMs = 10
	// downlinkQueueStepMs is the rise in a receiver's queueing delay that
	// goes out at once instead of with the next once-a-second refresh.
	downlinkQueueStepMs = 50
	// sourceQualityRefreshInterval is how often the hub re-reads the SFU's
	// own measurements between the senders' reports.
	sourceQualityRefreshInterval = 250 * time.Millisecond
	// sourceQualityKeepaliveInterval is how long an unchanged measured value
	// goes without being re-sent. The browser treats a sender's report older
	// than 5 s (remoteSourceQualityMaxAgeMs) as unknown, which lifts that
	// sender's camera cap, so a steady bad uplink must be re-sent well inside
	// that window. It is above sourceQualityMinInterval so a steady value does
	// not crowd out a real change.
	sourceQualityKeepaliveInterval = 2 * time.Second
	// sourceQualityReportMaxAge is the age past which the browser treats a
	// sender's own report as unknown (remoteSourceQualityMaxAgeMs).
	sourceQualityReportMaxAge = 5 * time.Second
)

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// sourceQualityMessage is the source_quality broadcast for participantID.
func sourceQualityMessage(participantID string, state *sourceQualityState) Message {
	return Message{Version: ProtocolVersion, Type: TypeSourceQuality, ParticipantID: participantID,
		UplinkLoss10: state.sentLoss10, AudioLoss10: state.sentAudioLoss10, UplinkJitterMs: state.sentJitterMs,
		AudioUplinkJitterMs: state.sentAudioJitterMs}
}

// noteSourceQuality relays what one participant's streams lose before they
// leave the SFU, so receivers do not charge it to their own links. Every
// stream a receiver gets carries its sender's uplink trouble on top of the
// receiver's own downlink, and the receiver cannot tell them apart: with
// every remote sender on a lossy uplink, a participant on a clean link used
// to read its own link as poor, step its camera down and pause it (B1 in
// docs/network-testing.md). The loss is the SFU's own measurement of the
// participant's packets it did not forward (media.Router.ForwardLoss),
// because a sender's own uplink report reads 0 % when the SFU's NACKs
// recover its packets too late to forward them; the sender's report is the
// fallback when nothing was measured. The jitter is likewise the SFU's
// measurement of what it forwards (media.Router.ForwardJitter), with the
// sender's report as the fallback. Receivers discount both (selectOwnLinkMeasurements in
// web/js/adaptation-policy.js). Relayed when something changed enough, at
// most once per sourceQualityMinInterval.
func (h *Hub) noteSourceQuality(c *client, reportedLoss10, jitterMs, audioJitterMs int, now time.Time) {
	participantID := c.participant.ID
	if participantID == "" {
		return
	}
	h.mu.Lock()
	state := h.sourceQuality[participantID]
	if state == nil {
		state = &sourceQualityState{}
		h.sourceQuality[participantID] = state
	}
	state.client = c
	state.reportedLoss10, state.reportedJitterMs, state.reportedAudioJitterMs = reportedLoss10, jitterMs, audioJitterMs
	state.reportedAt = now
	h.armSourceQualityRefreshLocked()
	h.mu.Unlock()
	h.relaySourceQuality(participantID, now)
}

// measuredSourceQuality is the SFU's own measurement of what participantID's
// audio and camera lose and queue before they are forwarded, or -1 per value
// it has not measured.
func (h *Hub) measuredSourceQuality(participantID string) (audioLoss10, videoLoss10, audioJitterMs, videoJitterMs int) {
	if h.forwardQualityForTest != nil {
		return h.forwardQualityForTest(participantID)
	}
	audioLoss10, videoLoss10 = h.router.ForwardLoss(participantID)
	audioJitterMs, videoJitterMs = h.router.ForwardJitter(participantID)
	return audioLoss10, videoLoss10, audioJitterMs, videoJitterMs
}

// relaySourceQuality tells the room what participantID's streams lose and
// queue before the SFU forwards them, when it changed enough. The loss and
// jitter are the SFU's own measurements: a sender's own report reads 0 %
// loss when the SFU's NACKs recover its packets too late to forward them
// (B1), and 0-1 ms jitter while its audio reaches receivers with 30-60 ms of
// uplink queueing (B13); the report is the fallback for a value the SFU has
// not measured. A worsening is relayed at once: until it arrives a receiver
// charges it to its own link. Other changes wait sourceQualityMinInterval.
// An unchanged value is re-sent once sourceQualityKeepaliveInterval has
// passed since the last send, as a freshness keepalive: the browser ages out
// a sender's report after 5 s and then lifts that sender's camera cap, which
// is the wrong way round for a steady bad uplink. The keepalive runs only when
// the SFU measured at least one value, and a value filled from the sender's
// own report is re-sent only while that report is under sourceQualityReportMaxAge
// old. So a mixed uplink (say, audio measured, video not) stays fresh while
// the sender keeps reporting, and once the sender stops, its self-reported
// value ages out in the browser. Nothing is re-sent while every SFU value is
// unmeasured (-1). Called on every refresh tick (refreshSourceQuality), so the
// keepalive needs no sender report.
func (h *Hub) relaySourceQuality(participantID string, now time.Time) {
	audioLoss10, videoLoss10, audioJitterMs, videoJitterMs := h.measuredSourceQuality(participantID)
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.sourceQuality[participantID]
	if state == nil || h.closed {
		return
	}
	// Whether the SFU measured anything, read before the sender's own report
	// fills in the unmeasured values. Only a measured value may be kept fresh
	// by the keepalive: a stale self-report must age out in the browser.
	measuredBySFU := audioLoss10 >= 0 || videoLoss10 >= 0 || audioJitterMs >= 0 || videoJitterMs >= 0
	// fromReport is whether a value below is the sender's own report rather
	// than the SFU's measurement.
	fromReport := false
	if videoLoss10 < 0 {
		videoLoss10 = state.reportedLoss10
		fromReport = true
	}
	if videoJitterMs < 0 {
		videoJitterMs = state.reportedJitterMs
		fromReport = true
	}
	if audioJitterMs < 0 {
		audioJitterMs = state.reportedAudioJitterMs
		fromReport = true
	}
	first := state.sentAt.IsZero()
	worse := videoLoss10-state.sentLoss10 >= sourceQualityLossStep ||
		audioLoss10-state.sentAudioLoss10 >= sourceQualityLossStep ||
		videoJitterMs-state.sentJitterMs >= sourceQualityJitterStepMs ||
		audioJitterMs-state.sentAudioJitterMs >= sourceQualityJitterStepMs
	changed := first || worse || absInt(videoLoss10-state.sentLoss10) >= sourceQualityLossStep ||
		absInt(audioLoss10-state.sentAudioLoss10) >= sourceQualityLossStep ||
		absInt(videoJitterMs-state.sentJitterMs) >= sourceQualityJitterStepMs ||
		absInt(audioJitterMs-state.sentAudioJitterMs) >= sourceQualityJitterStepMs ||
		(videoLoss10 < 0) != (state.sentLoss10 < 0) || (audioLoss10 < 0) != (state.sentAudioLoss10 < 0)
	if !changed {
		if !measuredBySFU || now.Sub(state.sentAt) < sourceQualityKeepaliveInterval {
			return
		}
		// A self-reported value is kept fresh only while the report is fresh.
		if fromReport && now.Sub(state.reportedAt) >= sourceQualityReportMaxAge {
			return
		}
	} else if !first && !worse && now.Sub(state.sentAt) < sourceQualityMinInterval {
		return
	}
	// Only what the room was actually told counts as sent. Between a resume
	// (or during a reconnect grace window) and the new client's first report,
	// state.client is the old, no longer admitted connection; recording a
	// change there without broadcasting it left the room on a stale value
	// until the next change.
	if _, admitted := h.roomMembers[state.client]; !admitted {
		return
	}
	state.sentLoss10, state.sentAudioLoss10, state.sentJitterMs, state.sentAudioJitterMs, state.sentAt =
		videoLoss10, audioLoss10, videoJitterMs, audioJitterMs, now
	raw := appendSourceQuality(make([]byte, 0, 160), participantID, state.sentLoss10, state.sentJitterMs, state.sentAudioJitterMs, state.sentAudioLoss10)
	for member := range h.roomMembers {
		if member != state.client {
			_ = member.writeRaw(raw)
		}
	}
}

// armSourceQualityRefreshLocked schedules the next refreshSourceQuality. The
// senders report about once a second, and each report used to be the only
// moment the SFU's measurements were read, so a sender's new loss or jitter
// reached receivers a second or two after it reached their own samples: long
// enough for a participant on a fast link to step down on it.
func (h *Hub) armSourceQualityRefreshLocked() {
	if h.closed || h.sourceQualityRefreshArmed || (len(h.sourceQuality) == 0 && len(h.roomMembers) == 0) {
		return
	}
	h.sourceQualityRefreshArmed = true
	if h.sourceQualityRefresh != nil {
		h.sourceQualityRefresh.Reset(sourceQualityRefreshInterval)
		return
	}
	fn := h.refreshSourceQualityFn
	if fn == nil {
		fn = h.refreshSourceQuality
	}
	h.sourceQualityRefresh = time.AfterFunc(sourceQualityRefreshInterval, fn)
}

// refreshSourceQuality re-reads the SFU's measurements for every participant
// with a source quality state and relays what changed, tells every room
// member its own downlink, then re-arms.
func (h *Hub) refreshSourceQuality() {
	h.mu.Lock()
	h.sourceQualityRefreshArmed = false
	if h.closed {
		h.mu.Unlock()
		return
	}
	// The buffer lives on this goroutine's stack: ticks can overlap, so a
	// shared scratch slice on the Hub would race.
	var idBuf [16]string
	participantIDs := idBuf[:0]
	for participantID := range h.sourceQuality {
		participantIDs = append(participantIDs, participantID)
	}
	h.mu.Unlock()
	now := time.Now()
	for _, participantID := range participantIDs {
		h.relaySourceQuality(participantID, now)
	}
	h.relayDownlinkQuality(now)
	h.relayViewersOverloaded(now)
	if h.router != nil {
		h.router.RefreshResendLimits()
		h.router.RefreshAudioLossHints(now)
	}
	h.mu.Lock()
	h.armSourceQualityRefreshLocked()
	h.mu.Unlock()
}

// sourcesWithViewersOverloaded is the router's SourcesWithViewersOverloaded:
// the participants every receiver of whose video is on an overloaded
// download, or nil.
func (h *Hub) sourcesWithViewersOverloaded() map[string]bool {
	if h.viewersOverloadedForTest != nil {
		return h.viewersOverloadedForTest()
	}
	if h.router == nil {
		return nil
	}
	return h.router.SourcesWithViewersOverloaded()
}

// overloadState is what viewers_overloaded tells one participant.
type overloadState struct{ viewers, listeners bool }

func (h *Hub) sourcesWithListenersOverloaded() map[string]bool {
	if h.listenersOverloadedForTest != nil {
		return h.listenersOverloadedForTest()
	}
	if h.router == nil {
		return nil
	}
	return h.router.SourcesWithListenersOverloaded()
}

// relayViewersOverloaded tells each room member whether every viewer of its
// video, and whether any listener of its microphone, is on an overloaded
// download: every sourceQualityMinInterval while
// that holds, so the browser can tell a fresh word from a stale one, at once
// when it starts, and once when it ends. A member that was never told
// anything is sent nothing while it does not hold, which is the common case:
// the tick then sends no message at all.
func (h *Hub) relayViewersOverloaded(now time.Time) {
	viewers, listeners := h.sourcesWithViewersOverloaded(), h.sourcesWithListenersOverloaded()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for c := range h.roomMembers {
		id := c.participant.ID
		if id == "" {
			continue
		}
		state := overloadState{viewers: viewers[id], listeners: listeners[id]}
		if state == c.viewersOverloadedSent && (state == overloadState{} || now.Sub(c.viewersOverloadedSentAt) < sourceQualityMinInterval) {
			continue
		}
		c.viewersOverloadedSent, c.viewersOverloadedSentAt = state, now
		_ = c.write(Message{Version: ProtocolVersion, Type: TypeViewersOverloaded, ParticipantID: id,
			ViewersOverloaded: state.viewers, ListenersOverloaded: state.listeners})
	}
}

// measuredDownlink is the SFU's measurement of participantID's download
// (media.Router.DownlinkQuality), or -1 for all three without one.
func (h *Hub) measuredDownlink(participantID string) (loss10, jitterMs, queueMs int) {
	if h.downlinkQualityForTest != nil {
		return h.downlinkQualityForTest(participantID)
	}
	if h.router == nil {
		return -1, -1, -1
	}
	return h.router.DownlinkQuality(participantID)
}

// relayDownlinkQuality tells each room member what its own download loses
// and queues, as the SFU measures it from the member's transport-cc feedback.
// A receiver used to estimate that from its inbound streams, discounting what
// each sender's uplink lost (source_quality); with every sender on a bad
// uplink, or reports that over-state a sender's loss, its own download loss
// was hidden or unmeasurable (B1, B14 in docs/network-testing.md). A
// worsening goes out at once; otherwise the current value is re-sent every
// sourceQualityMinInterval, which also tells the browser it is fresh.
// Nothing is sent without a measurement: the browser falls back to its own
// estimate once the last value is old.
func (h *Hub) relayDownlinkQuality(now time.Time) {
	// The participant ID is captured under the read lock: c.participant is
	// written under h.mu by the hand-state handler, so it must not be read
	// after the lock is released.
	type member struct {
		c  *client
		id string
	}
	h.mu.RLock()
	// Stack buffers for the common room size; append spills to the heap for a
	// larger one. Local to this call, since ticks can overlap.
	var memberBuf [16]member
	members := memberBuf[:0]
	for c := range h.roomMembers {
		if c.participant.ID != "" {
			members = append(members, member{c, c.participant.ID})
		}
	}
	h.mu.RUnlock()
	type reading struct {
		c                         *client
		loss10, jitterMs, queueMs int
	}
	var readBuf [16]reading
	readings := readBuf[:0]
	for _, m := range members {
		if loss10, jitterMs, queueMs := h.measuredDownlink(m.id); loss10 >= 0 && jitterMs >= 0 {
			readings = append(readings, reading{m.c, loss10, jitterMs, max(queueMs, 0)})
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	var buf []byte
	for _, read := range readings {
		c := read.c
		if _, admitted := h.roomMembers[c]; !admitted {
			continue
		}
		worse := read.loss10-c.downlinkSentLoss10 >= sourceQualityLossStep ||
			read.jitterMs-c.downlinkSentJitterMs >= sourceQualityJitterStepMs ||
			read.queueMs-c.downlinkSentQueueMs >= downlinkQueueStepMs
		if !c.downlinkSentAt.IsZero() && !worse && now.Sub(c.downlinkSentAt) < sourceQualityMinInterval {
			continue
		}
		c.downlinkSentAt, c.downlinkSentLoss10, c.downlinkSentJitterMs = now, read.loss10, read.jitterMs
		c.downlinkSentQueueMs = read.queueMs
		// Encoded directly, byte-for-byte as json.Marshal would encode the
		// Message (see appendDownlinkQuality); no Message is built or escapes.
		if buf == nil {
			buf = make([]byte, 0, 128*len(readings))
		}
		start := len(buf)
		buf = appendDownlinkQuality(buf, c.participant.ID, read.loss10, read.jitterMs, read.queueMs)
		frame := buf[start:len(buf):len(buf)]
		_ = c.writeRaw(frame)
	}
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host == r.Host
}

// Why the media session of a connection is being torn down, as logged with
// ice_failure_teardown.
const (
	teardownReasonICEFailed  = "ice_failed"
	teardownReasonDTLSFailed = "dtls_failed"
	teardownReasonDTLSClosed = "dtls_closed"
)

// scheduleICEFailureTeardown closes the signaling connection after a short
// grace period when the peer connection fails terminally: ICE failed, DTLS
// failed, or the participant closed the DTLS session. Without this, a failed
// peer connection keeps its participant, publications, and receiver
// subscriptions until the WebSocket heartbeat notices, leaving black tiles
// for up to a minute, or for good when the browser still answers the
// heartbeat. Closing the connection routes the participant through the
// ordinary reconnect flow. It reports false when the connection has already
// ended, so there is nothing to tear down.
func (h *Hub) scheduleICEFailureTeardown(c *client, reason string) bool {
	c.negotiationMu.Lock()
	defer c.negotiationMu.Unlock()
	if c.signalingEnded {
		return false
	}
	if c.iceFailureTimer != nil {
		return true
	}
	c.iceFailureTimer = time.AfterFunc(iceFailureTeardownDelay, func() {
		c.negotiationMu.Lock()
		c.iceFailureTimer = nil
		participantID := c.participantID
		conn := c.conn
		peer := c.peer
		c.negotiationMu.Unlock()
		// timer.Stop loses the race against an already-running callback, so
		// re-check the live ICE state: a connection that recovered at the same
		// moment the deadline fired must not be torn down.
		if conn == nil || h.iceConnectionRecovered(c) {
			return
		}
		// The library's close after a failed handshake can be reported
		// before the failure is (webrtc.Peer.watchDTLS).
		if reason == teardownReasonDTLSClosed && peer != nil && peer.DTLSFailed() {
			reason = teardownReasonDTLSFailed
		}
		h.Logger.Info("ice_failure_teardown", "participant_id", participantID, "reason", reason)
		_ = conn.Close()
	})
	return true
}

// streamLimitReached handles a participant that sent on far more stream ids
// than a browser does: its peer is already closed
// (internal/webrtc/stream_guard.go), but what the library kept for those ids
// is freed only once the peer is let go, so the participant is disconnected
// too, which ends in the usual teardown.
func (h *Hub) streamLimitReached(c *client, participantID string) func(kind string, streams int) {
	return func(kind string, streams int) {
		h.Logger.Warn("webrtc_stream_limit", "participant_id", participantID,
			"kind", kind, "streams", streams)
		c.negotiationMu.Lock()
		conn := c.conn
		c.negotiationMu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
	}
}

// iceConnectionRecovered reports whether the peer connection has returned to
// a progressing state since the failure timer was armed. ICE checking or
// connected counts only while DTLS has not failed and the connection is not
// closed: after a DTLS failure ICE can still report connected while the
// connection is failed (pion/webrtc/v4@v4.2.30 peerconnection.go:859) or
// already closed (see webrtc.Peer.watchDTLS), and neither recovers. The ICE
// state is read rather than the connection state because the library calls
// the ICE handler, which cancels the timer, before it updates the
// connection state (peerconnection.go:918-919): a restart's checking state
// is already visible here when the cancel loses the race.
func (h *Hub) iceConnectionRecovered(c *client) bool {
	c.negotiationMu.Lock()
	peer := c.peer
	c.negotiationMu.Unlock()
	if peer == nil || peer.Connection() == nil || peer.DTLSFailed() ||
		peer.Connection().ConnectionState() == pion.PeerConnectionStateClosed {
		return false
	}
	switch peer.Connection().ICEConnectionState() {
	case pion.ICEConnectionStateChecking, pion.ICEConnectionStateConnected, pion.ICEConnectionStateCompleted:
		return true
	default:
		return false
	}
}

// cancelICEFailureTeardown stops a pending ICE failure teardown, for example
// because negotiation is progressing again.
func (h *Hub) cancelICEFailureTeardown(c *client) {
	c.negotiationMu.Lock()
	defer c.negotiationMu.Unlock()
	if c.iceFailureTimer != nil {
		c.iceFailureTimer.Stop()
		c.iceFailureTimer = nil
	}
}

// endICEFailureTeardown stops a pending teardown for a connection that is
// ending anyway and keeps any later peer failure or close from arming one:
// the browser closes its old peer connection when it leaves or reconnects,
// and that close (or a failure of a peer kept for the reconnect grace
// window) must not be logged as a teardown of a connection already gone.
func (h *Hub) endICEFailureTeardown(c *client) {
	c.negotiationMu.Lock()
	defer c.negotiationMu.Unlock()
	c.signalingEnded = true
	if c.iceFailureTimer != nil {
		c.iceFailureTimer.Stop()
		c.iceFailureTimer = nil
	}
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Reserve before upgrading so unauthenticated sockets have their own bound.
	h.mu.Lock()
	if h.closed || h.pendingConnections >= h.maxPendingConnections {
		h.mu.Unlock()
		http.Error(w, "too many pending connections", http.StatusServiceUnavailable)
		return
	}
	h.pendingConnections++
	h.mu.Unlock()
	var releaseOnce sync.Once
	releasePending := func() {
		releaseOnce.Do(func() {
			h.mu.Lock()
			h.pendingConnections--
			h.mu.Unlock()
		})
	}
	defer releasePending()
	conn, err := h.Upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(maxSignalingMessageSize)
	pongWait := h.pongWait
	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	c := &client{
		conn:       conn,
		finished:   make(chan struct{}),
		outbound:   make(chan outFrame, outboundQueueSize),
		writerDone: make(chan struct{}),
		writeWait:  h.writeWait,
		remoteIP:   ratelimit.ClientIPWithTrustedProxyCIDRs(r, h.Config.Current().TrustedProxyCIDRs),
	}
	done := make(chan struct{})
	c.startWriter(done)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(done)
		_ = conn.Close()
		<-c.writerDone
		return
	}
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	admissionTimer := time.AfterFunc(h.joinTimeout, func() {
		h.expireAdmission(c)
	})
	defer admissionTimer.Stop()
	defer func() {
		close(done)
		conn.Close()
		<-c.writerDone
		h.endICEFailureTeardown(c)
		h.mu.Lock()
		delete(h.clients, c)
		delete(h.roomMembers, c)
		h.mu.Unlock()
		h.disconnect(c)
		close(c.finished)
	}()
	go func() {
		ticker := time.NewTicker(h.pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_ = conn.WriteControl(
					websocket.PingMessage,
					nil,
					time.Now().Add(5*time.Second),
				)
			case <-done:
				return
			}
		}
	}()

	var frame bytes.Buffer
	var msg Message
	for {
		msg = Message{}
		if err := readMessage(conn, &frame, &msg); err != nil {
			return
		}
		// A live client keeps exchanging data frames even when its pong
		// control frames are swallowed by an intermediary; every successful
		// read is proof of liveness.
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		if msg.Type == TypeJoin && c.participant.ID == "" {
			c.joinAttempts++
			if c.joinAttempts > maxJoinAttempts {
				c.writeAndFlush(Message{
					Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type,
					Error: "too many join attempts",
				})
				return
			}
		}
		if err := msg.Validate(); err != nil {
			// Invalid messages are otherwise invisible server-side: log the
			// rejection so production can tell whether clients are hitting
			// new validation (for example network_state bounds).
			h.Logger.Warn("invalid_message", "participant_id", c.participant.ID,
				"msg_type", msg.Type, "error", err.Error())
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
			continue
		}
		if msg.Type != TypeJoin {
			if c.participant.ID == "" {
				_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "join is required before this message"})
				continue
			}
			if msg.Type == TypeLeave {
				if msg.ParticipantID != c.participant.ID {
					_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "participant_id does not belong to this connection"})
					continue
				}
				c.intentionalLeave = true
				return
			}
			if msg.Type == TypeNetworkState && !c.allowNetworkState() {
				// Network state has its own budget, so a flood of other room
				// state cannot starve the periodic network report.
				h.Logger.Warn("network_state_rate_limited", "participant_id", c.participant.ID)
				_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "network state rate limit exceeded", Code: ErrorCodeRoomStateRateLimited})
				continue
			}
			if (msg.Type == TypeHandState || msg.Type == TypeScreenShare || msg.Type == TypePublishStatsSubscription) && !c.allowRoomStateSerialized() {
				// Room-wide state is not self-correcting, so the sender is told
				// its update did not go through, as with chat.
				h.Logger.Warn("room_state_rate_limited", "participant_id", c.participant.ID, "msg_type", msg.Type)
				_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "room state rate limit exceeded", Code: ErrorCodeRoomStateRateLimited})
				continue
			}
			if msg.Type == TypePing {
				_ = c.write(Message{Version: ProtocolVersion, Type: TypePong})
				continue
			}
			if msg.Type == TypeMediaState {
				h.handleMediaState(c, msg)
				continue
			}
			if msg.Type == TypeVideoSubscriptions {
				h.handleVideoSubscriptions(c, msg)
				continue
			}
			if msg.Type == TypeHandState {
				if msg.ParticipantID != c.participant.ID {
					_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "participant_id does not belong to this connection"})
					continue
				}
				changed, err := h.Meeting.SetRaisedHand(c.participant.ID, *msg.HandRaised)
				if err != nil {
					_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
					continue
				}
				for _, participant := range changed {
					if participant.ID == c.participant.ID {
						h.mu.Lock()
						c.participant = participant
						h.mu.Unlock()
					}
					raised := participant.RaisedHand
					h.broadcast(Message{
						Version: ProtocolVersion, Type: TypeHandState,
						ParticipantID: participant.ID, HandRaised: &raised,
						HandOrder: participant.HandOrder, HandVersion: participant.HandVersion,
					})
				}
				continue
			}
			if msg.Type == TypeNetworkState {
				msg.ParticipantID = c.participant.ID
				h.metrics.ObserveNetwork(msg.RTTMs, msg.PacketLoss10, msg.JitterMs, msg.VideoKbps, msg.AudioKbps)
				now := time.Now()
				h.noteSourceQuality(c, msg.UplinkLoss10, msg.UplinkJitterMs, msg.AudioUplinkJitterMs, now)
				h.notePublishStats(c, msg.Publish, msg.RTTMs, now)
				continue
			}
			if msg.Type == TypePublishStatsSubscription {
				h.setPublishStatsSubscription(c, *msg.Subscribed)
				continue
			}
			if msg.Type == TypeScreenShare {
				msg.ParticipantID = c.participant.ID
				if err := h.requestScreenShare(c, *msg.ScreenShareActive, msg.MediaStreamID, msg.MediaTrackID); err != nil {
					_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
				}
				continue
			}
			if msg.Type == TypeChat {
				if !c.allowChat() {
					// Unlike reactions (silently dropped), a dropped chat
					// message is user-meaningful, so the sender is told it
					// did not go through. The text is not echoed back.
					_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "chat message rate limit exceeded", Code: ErrorCodeChatRateLimited})
					continue
				}
				msg = roomMessage(c, msg)
				var entry *ChatHistoryEntry
				if h.Config.Current().RetainChatHistory {
					entry = &ChatHistoryEntry{
						ID: uuid.NewString(), ParticipantID: c.participant.ID, Author: c.participant.Name,
						Text: msg.ChatText, Timestamp: time.Now().UTC(),
					}
				}
				h.recordAndBroadcastChat(c, msg, entry)
				continue
			}
			if msg.Type == TypeReaction {
				if !c.allowReaction() {
					continue
				}
				msg = roomMessage(c, msg)
				h.broadcast(msg)
				continue
			}
			h.handleWebRTCMessage(c, msg)
			continue
		}
		if c.participant.ID != "" {
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "already joined"})
			continue
		}
		cfg := h.Config.Current()
		if cfg.MeetingPassword != "" && !h.passwordLimiter.AllowAttempt(c.remoteIP) {
			c.writeAndFlush(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "too many password attempts"})
			return
		}
		if !cfg.CheckMeetingPassword(msg.Password) {
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "invalid meeting password"})
			continue
		}
		if cfg.MeetingPassword != "" {
			h.passwordLimiter.RefundAttempt(c.remoteIP)
		}
		reconnectToken := msg.ReconnectToken
		if reconnectToken == "" {
			reconnectToken = h.tokenForJoinID(msg.JoinID)
		}
		h.mu.Lock()
		c.joinID = msg.JoinID
		h.mu.Unlock()
		participant, resumed, activeTakeover := h.reclaim(c, reconnectToken)
		var err error
		if !resumed {
			// The join holds h.mu so that expireChatHistory's occupancy check
			// cannot run between the join and the history it protects.
			h.mu.Lock()
			// A name already used in the room comes back with a number
			// appended. Seats held for a reconnect do not count: a reloaded
			// page joins again while its old seat is still held.
			held := make(map[string]struct{}, len(h.pending))
			for _, reconnect := range h.pending {
				held[reconnect.participant.ID] = struct{}{}
			}
			participant, err = h.Meeting.JoinIgnoring(msg.Name, func(id string) bool {
				_, ok := held[id]
				return ok
			})
			if err == nil {
				c.participant = participant
				c.participantID = participant.ID
				c.reconnectToken = uuid.NewString()
				h.activeTokens[c.reconnectToken] = c
			}
			h.mu.Unlock()
			if err != nil {
				if errors.Is(err, meeting.ErrMeetingFull) {
					h.broadcastRoomFull()
				}
				_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
				continue
			}
		}
		h.cancelChatHistoryExpiry(chatRoomID)
		c.opusDTX = cfg.OpusDTXEnabled
		c.videoCodecs = normalizeVideoCodecClaim(msg.VideoCodecs)
		h.router.SetAllowedVideoCodecs(h.Config.Current().EffectiveVideoCodecs())
		turnUsername, turnPassword := serverTURNCredentials(cfg, participant.ID, time.Now())
		c.peer, err = webrtc.NewPeerWithTURNURLsAndPortRangeAndPolicyAndAddresses(
			cfg.ServerSTUNURLs(), cfg.ServerTURNURLs(), turnUsername, turnPassword,
			cfg.ICEUDPPortMin, cfg.ICEUDPPortMax, cfg.ICEIPv4Only, cfg.ICETransportPolicy, cfg.ICEPublicIP, cfg.ICELocalIP(),
			h.Logger.With("participant_id", participant.ID),
		)
		if err != nil {
			// The reclaim already reserved the resumed slot; a hard failure
			// here must not hold that slot (plus a dead media reservation)
			// for the whole reconnect grace window. Drop the resume intent so
			// the disconnect treats this as a fresh, announced departure.
			c.resumed = false
			c.writeAndFlush(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "unable to initialize WebRTC"})
			return
		}
		c.peer.OnICECandidate(func(candidate pion.ICECandidateInit) {
			_ = c.sendOrQueueLocalCandidate(Message{
				Version: ProtocolVersion, Type: TypeCandidate,
				Candidate: candidate.Candidate, SDPMid: candidate.SDPMid,
				SDPMLineIndex: candidate.SDPMLineIndex,
			})
		})
		peer := c.peer
		// ICE progressing again cancels a pending teardown, unless DTLS has
		// failed: an ICE restart does not run DTLS again, so the connection
		// stays without media however often ICE reconnects.
		cancelUnlessDTLSFailed := func() {
			if !peer.DTLSFailed() {
				h.cancelICEFailureTeardown(c)
			}
		}
		c.peer.OnICEConnectionStateChange(func(state pion.ICEConnectionState) {
			event := "webrtc_state_changed"
			switch state {
			case pion.ICEConnectionStateConnected, pion.ICEConnectionStateCompleted:
				event = "webrtc_connected"
				cancelUnlessDTLSFailed()
			case pion.ICEConnectionStateChecking:
				cancelUnlessDTLSFailed()
			case pion.ICEConnectionStateDisconnected:
				event = "network_degraded"
			case pion.ICEConnectionStateFailed:
				event = "webrtc_failed"
				h.metrics.ConnectionFailed()
				h.scheduleICEFailureTeardown(c, teardownReasonICEFailed)
			}
			// A planned restart (relay rotation, method switch) passes through
			// checking and back to connected every few seconds; keep those two
			// transitions out of the info log. Anything else ends the planned
			// episode and is logged as before.
			level := slog.LevelInfo
			switch state {
			case pion.ICEConnectionStateChecking:
				if c.plannedRestart.Load() {
					level = slog.LevelDebug
				}
			case pion.ICEConnectionStateConnected, pion.ICEConnectionStateCompleted:
				if c.plannedRestart.Swap(false) {
					level = slog.LevelDebug
				}
			default:
				c.plannedRestart.Store(false)
				// A rotation that lost its path selects no pair to consume
				// the flag; the next selection is not part of it.
				c.pathRotation.Store(false)
			}
			h.Logger.Log(context.Background(), level, event, "participant_id", participant.ID, "ice_state", state.String())
		})
		// The kind of path (direct or through a TURN relay, UDP or TCP) is
		// otherwise only visible in the browser's webrtc-internals. Logged
		// once per selected pair, and at info only when it changed (see
		// icePathLog); no addresses, which the server does not log for
		// participants.
		var pathLog icePathLog
		c.peer.OnSelectedCandidatePairChange(func(path webrtc.ICEPath, prflxReplaced bool) {
			level := pathLog.selected(path, prflxReplaced, &c.pathRotation)
			h.Logger.Log(context.Background(), level, "webrtc_path", "participant_id", participant.ID,
				"local_type", path.LocalType, "remote_type", path.RemoteType,
				"protocol", path.Protocol, "family", path.Family, "relayed", path.Relayed())
		})
		// The ICE handler above sees neither a DTLS failure (ICE stays
		// connected) nor a DTLS close_notify from the participant (the
		// library closes the connection by itself; ICE closed is only
		// logged). Either way the participant would stay in the room with
		// dead tiles for as long as its WebSocket stays open.
		c.peer.OnDTLSFailure(func(iceConnected bool) {
			// A handshake cut short by an ICE failure is counted and
			// handled by the ICE handler.
			if iceConnected {
				h.Logger.Warn("webrtc_dtls_failed", "participant_id", participant.ID)
				h.metrics.ConnectionFailed()
			}
			h.scheduleICEFailureTeardown(c, teardownReasonDTLSFailed)
		})
		c.peer.OnConnectionStateChange(func(state pion.PeerConnectionState) {
			// Every close this server makes goes through Peer.Close
			// (teardown, superseded peer, stream guard), and those are
			// already ending the session. A failed state is either ICE or
			// DTLS failing, handled above.
			if state != pion.PeerConnectionStateClosed || peer.ClosedByServer() {
				return
			}
			// Still through the grace period: a leaving browser sends leave
			// on the WebSocket and closes its peer connection right after,
			// and close_notify may arrive first. Closing the socket at once
			// could drop the leave and hold the seat as reconnecting. The
			// normal close of the socket ends the teardown. The library also
			// closes the connection after a failed handshake (see
			// webrtc.Peer.watchDTLS); that one is logged as the failure.
			if h.scheduleICEFailureTeardown(c, teardownReasonDTLSClosed) && !peer.DTLSFailed() {
				h.Logger.Info("webrtc_closed_by_participant", "participant_id", participant.ID)
			}
		})
		c.peer.OnCiphersNegotiated(func(srtpCipher, dtlsCipher string) {
			h.Logger.Info("webrtc_ciphers", "participant_id", participant.ID,
				"srtp_cipher", srtpCipher, "dtls_cipher", dtlsCipher)
		})
		c.peer.OnStreamLimit(h.streamLimitReached(c, participant.ID))
		c.peer.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
			role := media.SourceRoleAudio
			if track.Kind() == pion.RTPCodecTypeVideo {
				role = media.SourceRoleCamera
				if streamID := h.screenShareStreamID(c); streamID != "" && track.StreamID() == streamID {
					role = media.SourceRoleScreen
				} else if trackID := h.screenShareTrackID(c); trackID != "" && track.ID() == trackID {
					role = media.SourceRoleScreen
				}
			}
			layer := ""
			if role == media.SourceRoleCamera {
				layer = media.CameraLayerFromRID(track.RID())
			}
			// Read the participant ID from the join-flow local instead of
			// c.participant: OnTrack runs on a Pion goroutine that does not
			// hold h.mu, so touching c.participant here would race the hand
			// state handler that rewrites it.
			h.router.Publish(participant.ID, role, c.peer, track, layer)
		})
		// The receiver's codecs must be known before it is registered, so its
		// first subscriptions already skip video it cannot decode.
		h.router.SetReceiverVideoCodecs(participant.ID, c.videoCodecs)
		h.router.Register(participant.ID, c.peer, func() error {
			return h.sendOffer(c, false)
		})
		if err := h.admit(c, participant, Message{Version: ProtocolVersion, Type: TypeParticipant, Participant: &participant,
			ReconnectToken: c.reconnectToken}, activeTakeover); err != nil {
			// Admission failed after reclaim (deadline or shutdown): the
			// resumed slot must not linger in a grace window with media
			// registered against a peer that will never produce tracks.
			c.resumed = false
			return
		}
		admissionTimer.Stop()
		releasePending()
		h.Logger.Info("participant_joined", "participant_id", participant.ID, "name", participant.Name)
		c.joined = true
		h.metrics.PeerJoined()
		if resumed {
			h.metrics.Reconnected()
		}
	}
}

func (c *client) allowReaction() bool {
	now := time.Now()
	if c.reactionWindowStart.IsZero() || now.Sub(c.reactionWindowStart) >= reactionBurstWindow {
		c.reactionWindowStart = now
		c.reactionCount = 0
	}
	if c.reactionCount >= reactionBurstLimit {
		return false
	}
	c.reactionCount++
	return true
}

func (c *client) allowChat() bool {
	now := time.Now()
	if c.chatWindowStart.IsZero() || now.Sub(c.chatWindowStart) >= chatBurstWindow {
		c.chatWindowStart = now
		c.chatCount = 0
	}
	if c.chatCount >= chatBurstLimit {
		return false
	}
	c.chatCount++
	return true
}

func (c *client) allowICERestart() bool {
	now := time.Now()
	if c.iceRestartWindowStart.IsZero() || now.Sub(c.iceRestartWindowStart) >= iceRestartBurstWindow {
		c.iceRestartWindowStart = now
		c.iceRestartCount = 0
	}
	if c.iceRestartCount >= iceRestartBurstLimit {
		return false
	}
	c.iceRestartCount++
	return true
}

func (c *client) allowRoomState() bool {
	now := time.Now()
	if c.roomStateWindowStart.IsZero() || now.Sub(c.roomStateWindowStart) >= roomStateBurstWindow {
		c.roomStateWindowStart = now
		c.roomStateCount = 0
	}
	if c.roomStateCount >= roomStateBurstLimit {
		return false
	}
	c.roomStateCount++
	return true
}

func (c *client) allowOffer() bool {
	now := time.Now()
	if c.offerWindowStart.IsZero() || now.Sub(c.offerWindowStart) >= offerBurstWindow {
		c.offerWindowStart = now
		c.offerCount = 0
	}
	if c.offerCount >= offerBurstLimit {
		return false
	}
	c.offerCount++
	return true
}

func (c *client) allowVideoSubscriptions() bool {
	now := time.Now()
	if c.videoSubscriptionsWindowStart.IsZero() || now.Sub(c.videoSubscriptionsWindowStart) >= videoSubscriptionsBurstWindow {
		c.videoSubscriptionsWindowStart = now
		c.videoSubscriptionsCount = 0
	}
	if c.videoSubscriptionsCount >= videoSubscriptionsBurstLimit {
		return false
	}
	c.videoSubscriptionsCount++
	return true
}

func (c *client) allowNetworkState() bool {
	now := time.Now()
	if c.networkStateWindowStart.IsZero() || now.Sub(c.networkStateWindowStart) >= networkStateBurstWindow {
		c.networkStateWindowStart = now
		c.networkStateCount = 0
	}
	if c.networkStateCount >= networkStateBurstLimit {
		return false
	}
	c.networkStateCount++
	return true
}

// allowRoomStateSerialized is allowRoomState for the read loop's hand and
// screen-share updates. The media-state retry timer shares this budget, so
// the counter is taken under deferMu.
func (c *client) allowRoomStateSerialized() bool {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	return c.allowRoomState()
}

// handleMediaState applies a media_state, or keeps it as the pending update
// when the room-state budget is spent. The latest rejected state is applied
// by a timer when the window reopens, so a dropped "camera resumed" is not
// lost; the sender gets no error because the update is still going out.
func (h *Hub) handleMediaState(c *client, msg Message) {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	if c.deferClosed {
		return
	}
	msg = roomMessage(c, msg)
	msg.prepare()
	if !c.allowRoomState() {
		h.Logger.Warn("media_state_rate_limited", "participant_id", msg.ParticipantID)
		c.deferLocked(&c.mediaStateDeferred, msg, roomStateRetryDelay(c), func() { h.flushMediaState(c) })
		return
	}
	c.clearDeferredLocked(&c.mediaStateDeferred)
	h.applyMediaState(c, msg)
}

func (h *Hub) flushMediaState(c *client) {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	pending := c.mediaStateDeferred
	if c.deferClosed || pending == nil {
		return
	}
	if !c.allowRoomState() {
		c.deferLocked(&c.mediaStateDeferred, pending.msg, roomStateRetryDelay(c), func() { h.flushMediaState(c) })
		return
	}
	c.clearDeferredLocked(&c.mediaStateDeferred)
	h.applyMediaState(c, pending.msg)
}

// applyMediaState records and fans out a prepared media_state. Callers hold
// c.deferMu. It reads only msg, never c.participant, because the retry timer
// runs on its own goroutine.
func (h *Hub) applyMediaState(c *client, msg Message) {
	participantID := msg.ParticipantID
	h.mu.Lock()
	previousState, hadPreviousState := h.mediaStates[participantID]
	h.mediaStates[participantID] = msg
	h.mu.Unlock()
	if msg.raw != nil {
		h.broadcastRawExcept(c, msg.raw)
	} else {
		h.broadcastExcept(c, msg)
	}
	if hadPreviousState && videoMediaStateBecameActive(previousState, msg) {
		h.router.RequestVideoKeyFrameForPublisher(participantID, func(err error) {
			h.Logger.Error("video_keyframe_request_failed", "participant_id", participantID,
				"direction", "publisher", "trigger", "media_state_resume", "error", err)
		})
	}
}

// handleVideoSubscriptions applies a subscription update, or keeps it as the
// pending update when the subscription budget is spent. Subscriptions are
// self-correcting only if the client sends again, and a client that finished
// its burst never does, so the pending update is applied by a timer.
func (h *Hub) handleVideoSubscriptions(c *client, msg Message) {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	if c.deferClosed {
		return
	}
	msg.ParticipantID = c.participant.ID
	if !c.allowVideoSubscriptions() {
		h.Logger.Warn("video_subscriptions_rate_limited", "participant_id", msg.ParticipantID,
			"camera_participants", len(msg.CameraParticipantIDs))
		c.deferLocked(&c.videoSubsDeferred, msg, videoSubscriptionsRetryDelay(c), func() { h.flushVideoSubscriptions(c) })
		return
	}
	c.clearDeferredLocked(&c.videoSubsDeferred)
	h.applyVideoSubscriptions(msg)
}

func (h *Hub) flushVideoSubscriptions(c *client) {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	pending := c.videoSubsDeferred
	if c.deferClosed || pending == nil {
		return
	}
	if !c.allowVideoSubscriptions() {
		c.deferLocked(&c.videoSubsDeferred, pending.msg, videoSubscriptionsRetryDelay(c), func() { h.flushVideoSubscriptions(c) })
		return
	}
	c.clearDeferredLocked(&c.videoSubsDeferred)
	h.applyVideoSubscriptions(pending.msg)
}

// applyVideoSubscriptions hands a subscription update to the router. It reads
// only msg, for the same reason applyMediaState does. A deferred update keeps
// its camera layer overrides because the whole message is what is deferred.
func (h *Hub) applyVideoSubscriptions(msg Message) {
	if h.setVideoSubscriptionsForTest != nil {
		h.setVideoSubscriptionsForTest(msg.ParticipantID, msg.CameraParticipantIDs, msg.CameraLayer, msg.CameraLayers)
		return
	}
	h.router.SetVideoSubscriptionsWithOverrides(msg.ParticipantID, msg.CameraParticipantIDs, msg.CameraLayer, msg.CameraLayers)
}

// roomStateRetryDelay is the time until the room-state window reopens. It is
// only meaningful right after allowRoomState refused, with deferMu held.
func roomStateRetryDelay(c *client) time.Duration {
	return time.Until(c.roomStateWindowStart.Add(roomStateBurstWindow))
}

// videoSubscriptionsRetryDelay is the time until the subscription window
// reopens. It is only meaningful right after allowVideoSubscriptions refused,
// with deferMu held.
func videoSubscriptionsRetryDelay(c *client) time.Duration {
	return time.Until(c.videoSubscriptionsWindowStart.Add(videoSubscriptionsBurstWindow))
}

// deferLocked keeps msg as the client's pending update in slot and arms its
// timer to call retry after delay, replacing any older pending update. Callers
// hold c.deferMu.
func (c *client) deferLocked(slot **deferredUpdate, msg Message, delay time.Duration, retry func()) {
	if *slot != nil {
		(*slot).timer.Stop()
	}
	if delay < time.Millisecond {
		delay = time.Millisecond
	}
	pending := &deferredUpdate{msg: msg}
	pending.timer = time.AfterFunc(delay, retry)
	*slot = pending
}

// clearDeferredLocked drops the pending update in slot, if any, because a newer
// update was accepted. Callers hold c.deferMu.
func (c *client) clearDeferredLocked(slot **deferredUpdate) {
	if *slot != nil {
		(*slot).timer.Stop()
		*slot = nil
	}
}

// cancelDeferred drops every pending update and stops their timers when the
// connection ends. A retry that fires later does nothing, so it cannot
// announce a participant the room has already removed.
func (c *client) cancelDeferred() {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	c.deferClosed = true
	c.clearDeferredLocked(&c.videoSubsDeferred)
	c.clearDeferredLocked(&c.mediaStateDeferred)
}

// readMessage reads one text frame into frame, a per-connection buffer that
// is reused across frames, and decodes it. The decoded strings are copies, so
// the buffer can be overwritten by the next frame.
func readMessage(conn *websocket.Conn, frame *bytes.Buffer, message *Message) error {
	messageType, reader, err := conn.NextReader()
	if err != nil {
		return err
	}
	if messageType != websocket.TextMessage {
		return fmt.Errorf("signaling messages must be text")
	}
	frame.Reset()
	if _, err := frame.ReadFrom(reader); err != nil {
		return err
	}
	return decodeMessage(frame.Bytes(), message)
}

func decodeMessage(payload []byte, message *Message) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(message); err != nil {
		return err
	}
	// Decode stops after the one object; only JSON whitespace may follow it.
	for _, b := range payload[decoder.InputOffset():] {
		switch b {
		case ' ', '\t', '\r', '\n':
		default:
			return fmt.Errorf("signaling message must contain one JSON object")
		}
	}
	return nil
}

func (h *Hub) handleWebRTCMessage(c *client, msg Message) {
	switch msg.Type {
	case TypeOffer:
		if !c.allowOffer() {
			h.Logger.Warn("offer_rate_limited", "participant_id", c.participant.ID)
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "offer rate limit exceeded", Code: ErrorCodeOfferRateLimited})
			return
		}
		// Checked after the rate limit, which bounds the parsing, and before
		// the negotiation lock, which the parse does not need. A refused
		// offer never reaches pion, so the peer's descriptions are untouched
		// and the browser can offer again.
		if err := rejectApplicationSection(msg.SDP); err != nil {
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error(), Code: ErrorCodeOfferRejected})
			return
		}
		c.negotiationMu.Lock()
		if c.offerInFlight {
			// The server is the impolite offerer. The browser's polite
			// negotiation path rolls back its colliding offer and answers
			// this server offer instead.
			c.negotiationMu.Unlock()
			return
		}
		// Refused before SetRemoteOffer, so pion never sees the candidates.
		if err := c.checkSDPCandidateBudgetLocked(msg.SDP); err != nil {
			c.negotiationMu.Unlock()
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error(), Code: ErrorCodeOfferRejected})
			return
		}
		if err := c.peer.SetRemoteOffer(msg.SDP); err != nil {
			c.negotiationMu.Unlock()
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error(), Code: ErrorCodeOfferRejected})
			return
		}
		c.noteRemoteICEGeneration(msg.SDP)
		if err := applyPendingCandidates(c, c.peer); err != nil {
			c.negotiationMu.Unlock()
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error(), Code: ErrorCodeOfferRejected})
			return
		}
		c.remoteDescription = true
		wasNegotiationReady := c.negotiationReady
		c.negotiationReady = false
		answer, err := c.peer.CreateAnswer()
		if err != nil {
			c.negotiationReady = wasNegotiationReady
			c.negotiationMu.Unlock()
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error(), Code: ErrorCodeOfferRejected})
			return
		}
		c.negotiationMu.Unlock()
		if err := c.write(Message{Version: ProtocolVersion, Type: TypeAnswer, SDP: c.outboundSDP(answer)}); err != nil {
			return
		}
		h.router.RequestVideoKeyFrame(c.participant.ID, func(err error) {
			h.Logger.Error("video_keyframe_request_failed", "participant_id", c.participant.ID, "error", err)
		})
		c.negotiationMu.Lock()
		if err := c.flushPendingLocalCandidates(); err != nil {
			h.Logger.Error("ice_candidate_write_failed", "participant_id", c.participant.ID, "error", err)
		}
		c.negotiationReady = true
		shouldOffer := c.pendingOffer
		iceRestart := c.pendingICERestart
		c.pendingOffer = false
		c.pendingICERestart = false
		c.negotiationMu.Unlock()
		if shouldOffer {
			_ = h.sendOffer(c, iceRestart)
		}
	case TypeAnswer:
		c.negotiationMu.Lock()
		if !c.offerInFlight {
			c.negotiationMu.Unlock()
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: "no offer in flight"})
			return
		}
		// Pion would start SCTP for an answer that appends an application
		// section to a renegotiation offer, so the answer is checked like a
		// browser offer. A refused answer never reaches pion and takes the
		// same error path as one pion refuses.
		err := rejectApplicationSection(msg.SDP)
		if err == nil {
			err = applyRemoteAnswer(c, c.peer, msg.SDP)
		}
		// The media-section scan walks the full SDP; compute it only when the
		// debug record will actually be emitted.
		if h.Logger.Enabled(context.Background(), slog.LevelDebug) {
			h.Logger.Debug("sdp_answer_received",
				"participant_id", c.participantID,
				"bytes", len(msg.SDP),
				"media_sections", strings.Count(msg.SDP, "\nm="),
				"error", err,
			)
		}
		completedICERestart := c.offerICERestart
		c.offerICERestart = false
		shouldOffer := c.offerInFlight && c.pendingOffer
		pendingICERestart := c.pendingICERestart
		rotationOnly := c.settleRestartKeyFramesLocked(completedICERestart, pendingICERestart)
		c.offerInFlight = false
		c.pendingOffer = false
		c.pendingICERestart = false
		c.negotiationMu.Unlock()
		if err != nil {
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
		} else if !rotationOnly {
			if completedICERestart {
				// A restart that is not a pure rotation may have lost packets on
				// every sender, so every selected publisher is asked, not only the
				// new senders.
				h.router.RequestVideoKeyFrameAfterRestart(c.participant.ID, func(err error) {
					h.Logger.Error("video_keyframe_request_failed", "participant_id", c.participant.ID, "error", err)
				})
				h.router.RequestVideoKeyFrameForPublisher(c.participant.ID, func(err error) {
					h.Logger.Error("video_keyframe_request_failed", "participant_id", c.participant.ID, "direction", "publisher", "error", err)
				})
			} else {
				h.router.RequestVideoKeyFrame(c.participant.ID, func(err error) {
					h.Logger.Error("video_keyframe_request_failed", "participant_id", c.participant.ID, "error", err)
				})
			}
		}
		if shouldOffer {
			_ = h.sendOffer(c, pendingICERestart)
		}
	case TypeCandidate:
		c.negotiationMu.Lock()
		err := addOrQueueCandidate(c, c.peer, msg)
		// Every later candidate of the generation is refused too; only the
		// first refusal is logged.
		firstRefusal := errors.Is(err, errTooManyRemoteCandidates) && !c.remoteLimitLogged
		if firstRefusal {
			c.remoteLimitLogged = true
		}
		c.negotiationMu.Unlock()
		if firstRefusal {
			h.Logger.Warn("ice_candidate_limit_reached", "participant_id", c.participant.ID,
				"limit", maxRemoteCandidatesPerGeneration)
		}
		if err != nil {
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
		}
	case TypeICERestart:
		if !c.allowICERestart() {
			// The browser's generic error path rearms its bounded recovery retry;
			// silently dropping would leave restartRequested latched.
			h.Logger.Warn("ice_restart_rate_limited", "participant_id", c.participant.ID)
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type,
				Error: "ice restart rate limit exceeded", Code: ErrorCodeICERestartRateLimited})
			return
		}
		h.metrics.ICERestartRequested(msg.Reason)
		c.plannedRestart.Store(msg.Reason != "")
		c.pathRotation.Store(msg.Reason == ICERestartReasonRotate)
		if msg.Reason != ICERestartReasonRotate {
			c.negotiationMu.Lock()
			c.noteOfferNeedsKeyFramesLocked()
			c.negotiationMu.Unlock()
		}
		if msg.Reason != "" {
			h.Logger.Debug("ice_restart_planned", "participant_id", c.participant.ID, "reason", msg.Reason)
		}
		if err := h.sendOffer(c, true); err != nil {
			// No restart, so no rotated pair will consume the flag.
			c.pathRotation.Store(false)
			_ = c.write(Message{Version: ProtocolVersion, Type: TypeError, RequestType: msg.Type, Error: err.Error()})
		}
	}
}

// noteOfferNeedsKeyFramesLocked marks the in-flight or next offer as one whose
// answer must be followed by keyframe requests even if it is an ICE restart.
// The caller holds negotiationMu.
func (c *client) noteOfferNeedsKeyFramesLocked() {
	c.restartKeyFrameWanted = true
}

// settleRestartKeyFramesLocked reports whether the answer just applied
// completed a pure relay-rotation restart, in which case the post-answer
// keyframe requests are skipped. A restart still queued behind this answer
// keeps the flag for its own answer. The caller holds negotiationMu.
func (c *client) settleRestartKeyFramesLocked(completedICERestart, pendingICERestart bool) bool {
	rotationOnly := completedICERestart && !c.restartKeyFrameWanted
	if !pendingICERestart {
		c.restartKeyFrameWanted = false
	}
	return rotationOnly
}

func applyRemoteAnswer(c *client, peer answerCandidatePeer, sdp string) error {
	// Refused before SetRemoteAnswer, like an offer over the budget.
	if err := c.checkSDPCandidateBudgetLocked(sdp); err != nil {
		return err
	}
	if err := peer.SetRemoteAnswer(sdp); err != nil {
		return err
	}
	c.noteRemoteICEGeneration(sdp)
	c.remoteDescription = true
	return applyPendingCandidates(c, peer)
}

func addOrQueueCandidate(c *client, peer candidatePeer, candidate Message) error {
	if !c.remoteDescription {
		if len(c.pendingCandidates) >= maxPendingCandidates {
			return fmt.Errorf("too many queued ICE candidates")
		}
		c.pendingCandidates = append(c.pendingCandidates, queuedICECandidate{
			candidate: candidate.Candidate, sdpMid: candidate.SDPMid, sdpMLineIndex: candidate.SDPMLineIndex,
		})
		return nil
	}
	// The empty end-of-candidates marker adds no candidate, so it is not
	// counted and still reaches the peer after the limit.
	if candidate.Candidate == "" {
		return peer.AddICECandidate(candidate.Candidate, candidate.SDPMid, candidate.SDPMLineIndex)
	}
	key := remoteCandidateKey(candidate.Candidate)
	fresh := c.isFreshRemoteCandidate(key)
	if fresh && c.remoteCandidates >= maxRemoteCandidatesPerGeneration {
		return errTooManyRemoteCandidates
	}
	if err := peer.AddICECandidate(candidate.Candidate, candidate.SDPMid, candidate.SDPMLineIndex); err != nil {
		return err
	}
	if fresh {
		c.countRemoteCandidateLocked(key)
	}
	return nil
}

// errTooManyRemoteCandidates refuses an offer, answer or trickled candidate
// that would take the generation past maxRemoteCandidatesPerGeneration.
var errTooManyRemoteCandidates = errors.New("too many ICE candidates")

// remoteCandidateKey names a remote candidate for the generation's budget. A
// trickled candidate and the a=candidate line that carries it in an SDP differ
// only by the "a=" prefix.
func remoteCandidateKey(candidate string) string {
	return strings.TrimPrefix(strings.TrimSpace(candidate), "a=")
}

// isFreshRemoteCandidate reports whether the current generation has not yet
// counted the candidate named by key.
func (c *client) isFreshRemoteCandidate(key string) bool {
	_, counted := c.remoteCandidateSeen[key]
	return !counted
}

// countRemoteCandidateLocked counts a candidate applied in the current
// generation. The caller holds negotiationMu and has checked it is fresh.
func (c *client) countRemoteCandidateLocked(key string) {
	if c.remoteCandidateSeen == nil {
		c.remoteCandidateSeen = make(map[string]struct{})
	}
	c.remoteCandidateSeen[key] = struct{}{}
	c.remoteCandidates++
}

// resetRemoteCandidatesLocked starts a fresh candidate budget, as a new ICE
// generation does. The caller holds negotiationMu.
func (c *client) resetRemoteCandidatesLocked() {
	c.remoteCandidates = 0
	c.remoteCandidateSeen = nil
	c.remoteLimitLogged = false
}

// checkSDPCandidateBudgetLocked refuses an offer or answer whose new
// a=candidate lines would take its generation past
// maxRemoteCandidatesPerGeneration. It counts nothing: the lines are counted
// by noteRemoteICEGeneration once the description is applied. The generation
// is the one noteRemoteICEGeneration will set, so a new ICE username fragment
// starts from an empty budget. The caller holds negotiationMu.
func (c *client) checkSDPCandidateBudgetLocked(sdp string) error {
	counted := c.remoteCandidateSeen
	if ufrag := sdpICEUfrag(sdp); ufrag != "" && ufrag != c.remoteICEUfrag {
		counted = nil
	}
	fresh := 0
	for _, key := range sdpCandidateKeys(sdp) {
		if _, ok := counted[key]; !ok {
			fresh++
		}
	}
	if len(counted)+fresh > maxRemoteCandidatesPerGeneration {
		return errTooManyRemoteCandidates
	}
	return nil
}

// noteRemoteICEGeneration records the ICE username fragment of a remote
// description just applied. A new fragment is an ICE restart: pion detects a
// browser-initiated one the same way (pion webrtc peerconnection.go:1413,
// haveRemoteCredentialsChange) and the agent's Restart discards the previous
// generation's remote candidates (the forked ice agent.go Restart), so the
// candidate budget starts over. The description's a=candidate lines count
// toward the generation. The caller holds negotiationMu and has passed
// checkSDPCandidateBudgetLocked for sdp.
func (c *client) noteRemoteICEGeneration(sdp string) {
	if ufrag := sdpICEUfrag(sdp); ufrag != "" && ufrag != c.remoteICEUfrag {
		c.remoteICEUfrag = strings.Clone(ufrag)
		c.resetRemoteCandidatesLocked()
	}
	for _, key := range sdpCandidateKeys(sdp) {
		if c.isFreshRemoteCandidate(key) {
			c.countRemoteCandidateLocked(key)
		}
	}
}

// sdpICEUfrag returns the first a=ice-ufrag value of an SDP. Bundled media
// sections share one ICE transport, so the first is the one that applies.
func sdpICEUfrag(sdp string) string {
	const attribute = "\na=ice-ufrag:"
	start := strings.Index(sdp, attribute)
	if start < 0 {
		return ""
	}
	value := sdp[start+len(attribute):]
	if end := strings.IndexAny(value, "\r\n"); end >= 0 {
		value = value[:end]
	}
	return strings.TrimSpace(value)
}

func applyPendingCandidates(c *client, peer candidatePeer) error {
	pending := c.pendingCandidates
	c.pendingCandidates = nil
	for index, candidate := range pending {
		// Each candidate counts as it is applied, after the description's own
		// lines. Once the generation's budget is used up the rest of the queue
		// is dropped, not applied: the end-of-candidates marker is not a
		// candidate and always passes.
		key := ""
		fresh := false
		if candidate.candidate != "" {
			key = remoteCandidateKey(candidate.candidate)
			fresh = c.isFreshRemoteCandidate(key)
			if fresh && c.remoteCandidates >= maxRemoteCandidatesPerGeneration {
				continue
			}
		}
		if err := peer.AddICECandidate(candidate.candidate, candidate.sdpMid, candidate.sdpMLineIndex); err != nil {
			// Keep the not-yet-applied candidates queued so one malformed
			// candidate does not discard the valid ones behind it.
			c.pendingCandidates = append(append([]queuedICECandidate(nil), pending[index+1:]...), c.pendingCandidates...)
			return err
		}
		if fresh {
			c.countRemoteCandidateLocked(key)
		}
	}
	return nil
}

func (h *Hub) sendOffer(c *client, iceRestart bool) error {
	if iceRestart {
		h.refreshServerICEServers(c)
	}
	return sendOfferWithPeer(c, c.peer, iceRestart)
}

// refreshServerICEServers gives the SFU's own peer fresh TURN credentials
// before an ICE restart. The credentials issued at join expire after
// TURN_CREDENTIAL_TTL_SECONDS, and the restart gathers relay candidates with
// whatever the peer holds. It uses the server-side STUN and TURN lists, as the
// join does, so a restart never adds servers the join left out. A failure is
// logged; the restart proceeds with the current servers.
func (h *Hub) refreshServerICEServers(c *client) {
	if c.peer == nil {
		return
	}
	// c.participant is rewritten under h.mu by hand-state updates, so read the
	// ID under the lock.
	h.mu.RLock()
	participantID := c.participant.ID
	h.mu.RUnlock()
	cfg := h.Config.Current()
	username, password := serverTURNCredentials(cfg, participantID, time.Now())
	servers := webrtc.ICEServersFor(cfg.ServerSTUNURLs(), cfg.ServerTURNURLs(), username, password)
	if err := c.peer.RefreshICEServers(servers); err != nil {
		h.Logger.Warn("ice_servers_refresh_failed", "participant_id", participantID, "error", err)
	}
}

// serverTURNCredentials returns the TURN credentials the SFU's own peer for
// participantID uses. Time-limited credentials are issued when a shared secret
// is configured; otherwise the static configured pair is used. Join and every
// ICE restart call it, so both build their peer's ICE servers the same way.
func serverTURNCredentials(cfg *config.Config, participantID string, now time.Time) (string, string) {
	if username, password, ok := cfg.TURNCredentials(participantID, now); ok {
		return username, password
	}
	return cfg.TURNUsername, cfg.TURNPassword
}

func sendOfferWithPeer(c *client, peer offerPeer, iceRestart bool) error {
	c.negotiationMu.Lock()
	if !c.negotiationReady {
		c.pendingOffer = true
		c.pendingICERestart = c.pendingICERestart || iceRestart
		if !iceRestart {
			// A queued renegotiation may be merged into a restart offer.
			c.noteOfferNeedsKeyFramesLocked()
		}
		c.negotiationMu.Unlock()
		return nil
	}
	if c.offerInFlight {
		c.pendingOffer = true
		c.pendingICERestart = c.pendingICERestart || iceRestart
		if !iceRestart {
			// A queued renegotiation may be merged into a restart offer.
			c.noteOfferNeedsKeyFramesLocked()
		}
		c.negotiationMu.Unlock()
		return nil
	}
	c.offerInFlight = true
	c.offerICERestart = iceRestart
	previousRemoteDescription := c.remoteDescription
	if iceRestart {
		// Browser candidates gathered for the restarted ICE credentials must
		// wait until their answer becomes the active remote description. The
		// restart also drops the agent's remote candidates, so the new
		// generation gets a fresh candidate budget.
		c.remoteDescription = false
		c.resetRemoteCandidatesLocked()
	}
	offer, err := peer.CreateOffer(iceRestart)
	if err != nil {
		c.offerInFlight = false
		c.offerICERestart = false
		c.remoteDescription = previousRemoteDescription
		c.negotiationMu.Unlock()
		return err
	}
	err = c.write(Message{Version: ProtocolVersion, Type: TypeOffer, SDP: c.outboundSDP(offer)})
	if err == nil {
		// SDP size telemetry, logged only after a successful write: offer
		// bytes grow with m-line count, and when they approach
		// maxSignalingMessageSize the connection is torn down on read — this
		// line is the early warning that feeds the renegotiation-slimming
		// work (single-sender simulcast). sendOfferWithPeer is package-level
		// (no hub logger), so the default logger carries the debug line.
		if slog.Default().Enabled(context.Background(), slog.LevelDebug) {
			slog.Default().Debug("sdp_offer_sent",
				"participant_id", c.participantID,
				"bytes", len(offer),
				"media_sections", strings.Count(offer, "\nm="),
				"ice_restart", iceRestart,
			)
		}
	} else {
		c.offerInFlight = false
		c.offerICERestart = false
		c.remoteDescription = previousRemoteDescription
	}
	c.negotiationMu.Unlock()
	return err
}

// write enqueues a message for the client's writer goroutine. It never blocks:
// fan-out from other clients' read loops must not stall on a slow consumer. A
// full queue means the connection is not draining, so it is closed and the
// read loop's cleanup path takes over.
func (c *client) write(msg Message) error {
	return c.writePrepared(&msg)
}

// outFrame is one entry in a client's outbound queue. Exactly one of raw and
// msg is set: raw is a payload already encoded by the sender (a downlink
// measurement), and msg is a Message the writer encodes, or a flush sentinel.
// Queueing pre-encoded bytes keeps a Message off the heap for that send.
type outFrame struct {
	raw []byte
	msg *Message
}

// writePrepared enqueues a message pointer for the client's writer goroutine.
// Broadcast fan-out passes the same *Message to every member: the writers only
// read msg.raw and msg.flush (WriteMessage copies the payload onto the wire
// before returning), and the channel send establishes the happens-before edge.
// The shared struct is therefore immutable once enqueued — never mutate a
// Message after passing it here. Like write, it never blocks: a full queue
// closes the connection.
func (c *client) writePrepared(msg *Message) error {
	return c.enqueue(outFrame{msg: msg})
}

// writeRaw enqueues a payload that is already encoded as a JSON message.
// It has the same non-blocking, close-on-full behavior as writePrepared.
func (c *client) writeRaw(raw []byte) error {
	return c.enqueue(outFrame{raw: raw})
}

func (c *client) enqueue(frame outFrame) error {
	if c.conn == nil || c.outbound == nil {
		return errors.New("client connection is not initialized")
	}
	select {
	case c.outbound <- frame:
		return nil
	default:
		_ = c.conn.Close()
		return fmt.Errorf("outbound queue is full")
	}
}

// writeFrame serializes one queued frame onto the connection. Called only from
// the writer goroutine, so no additional locking is required alongside the
// concurrent WriteControl pings.
func (c *client) writeFrame(frame outFrame) error {
	if frame.msg != nil && frame.msg.flush != nil {
		// A bare flush sentinel carries no payload and must not reach the
		// wire; it only signals that everything queued before it was written.
		close(frame.msg.flush)
		return nil
	}
	writeWait := c.writeWait
	if writeWait <= 0 {
		writeWait = websocketWriteWait
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
		return err
	}
	// Broadcasts serialize once and share the encoded bytes; WriteMessage
	// copies the payload onto the wire before returning.
	payload := frame.raw
	if payload == nil {
		payload = frame.msg.raw
	}
	if payload == nil {
		var err error
		if payload, err = json.Marshal(frame.msg); err != nil {
			return err
		}
	}
	// Compress only frames large enough to gain from it (SDP, join replay);
	// deflating a 100-byte control message costs CPU and saves nothing. A
	// no-op when the client did not negotiate permessage-deflate.
	c.conn.EnableWriteCompression(len(payload) >= compressedFrameMinBytes)
	if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		return err
	}
	return c.conn.SetWriteDeadline(time.Time{})
}

// flushOutbound waits until every message enqueued so far has been handed to
// the connection (or the writer gave up). It returns immediately when the
// writer has already exited.
func (c *client) flushOutbound() {
	if c.conn == nil || c.outbound == nil {
		return
	}
	sentinel := &Message{flush: make(chan struct{})}
	select {
	case c.outbound <- outFrame{msg: sentinel}:
		select {
		case <-sentinel.flush:
		case <-c.writerDone:
		}
	case <-c.writerDone:
	}
}

// writeAndFlush delivers a final message on a connection that is about to
// close, so it is not silently discarded by the cleanup path.
func (c *client) writeAndFlush(msg Message) {
	_ = c.write(msg)
	c.flushOutbound()
}

// startWriter launches the goroutine that serializes outbound frames for this
// client. It exits when stop is closed or a frame write fails; closing the
// connection unblocks an in-flight frame write immediately.
func (c *client) startWriter(stop <-chan struct{}) {
	go func() {
		defer close(c.writerDone)
		for {
			select {
			case <-stop:
				return
			case frame := <-c.outbound:
				if err := c.writeFrame(frame); err != nil {
					_ = c.conn.Close()
					return
				}
			}
		}
	}()
}

func (c *client) sendOrQueueLocalCandidate(candidate Message) error {
	c.negotiationMu.Lock()
	defer c.negotiationMu.Unlock()
	if !c.negotiationReady {
		c.pendingLocalCandidates = append(c.pendingLocalCandidates, queuedICECandidate{
			candidate: candidate.Candidate, sdpMid: candidate.SDPMid, sdpMLineIndex: candidate.SDPMLineIndex,
		})
		return nil
	}
	return c.write(candidate)
}

// flushPendingLocalCandidates must be called with negotiationMu held. Each
// queued candidate is rebuilt into the same TypeCandidate message that
// sendOrQueueLocalCandidate would have written directly.
func (c *client) flushPendingLocalCandidates() error {
	pending := c.pendingLocalCandidates
	c.pendingLocalCandidates = nil
	for index, queued := range pending {
		candidate := Message{
			Version: ProtocolVersion, Type: TypeCandidate,
			Candidate: queued.candidate, SDPMid: queued.sdpMid, SDPMLineIndex: queued.sdpMLineIndex,
		}
		if err := c.write(candidate); err != nil {
			c.pendingLocalCandidates = append(pending[index:], c.pendingLocalCandidates...)
			return err
		}
	}
	return nil
}

func (h *Hub) broadcast(msg Message) {
	h.broadcastToRoom(msg)
}

func (h *Hub) broadcastExcept(excluded *client, msg Message) {
	msg.prepare()
	// Fan out directly under the read lock: writePrepared never blocks (a full
	// queue closes the connection), so collecting a slice first would only
	// allocate per broadcast.
	h.mu.RLock()
	for c := range h.roomMembers {
		if c != excluded {
			_ = c.writePrepared(&msg)
		}
	}
	h.mu.RUnlock()
}

// broadcastRawExcept fans out an already-encoded message to every room member except excluded.
func (h *Hub) broadcastRawExcept(excluded *client, raw []byte) {
	h.mu.RLock()
	for c := range h.roomMembers {
		if c != excluded {
			_ = c.writeRaw(raw)
		}
	}
	h.mu.RUnlock()
}

// broadcastExceptLocked is broadcastExcept for a caller that already holds
// h.mu (read or write).
func (h *Hub) broadcastExceptLocked(excluded *client, msg Message) {
	msg.prepare()
	for c := range h.roomMembers {
		if c != excluded {
			_ = c.writePrepared(&msg)
		}
	}
}

func (h *Hub) broadcastToRoom(msg Message) {
	msg.prepare()
	h.mu.RLock()
	for c := range h.roomMembers {
		_ = c.writePrepared(&msg)
	}
	h.mu.RUnlock()
}

// broadcastRoomFull tells the room that a join was refused for capacity, at
// most once per roomFullNoticeInterval.
func (h *Hub) broadcastRoomFull() {
	h.mu.Lock()
	now := time.Now()
	if !h.lastRoomFullNotice.IsZero() && now.Sub(h.lastRoomFullNotice) < roomFullNoticeInterval {
		h.mu.Unlock()
		return
	}
	h.lastRoomFullNotice = now
	h.mu.Unlock()
	h.broadcastToRoom(Message{Version: ProtocolVersion, Type: TypeRoomFull})
}
