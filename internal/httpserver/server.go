package httpserver

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	"SlowMeet/internal/ratelimit"
	"SlowMeet/internal/signaling"
	webassets "SlowMeet/web"
)

// Password attempts on password-checking surfaces are throttled per client IP
// to blunt online guessing.
const (
	passwordFailuresPerMinute = 10
	passwordFailureBurst      = 10
)

type Server struct {
	handler http.Handler
	hub     *signaling.Hub
	ready   atomic.Bool
	// turnStats reports what the built-in TURN relay holds open, for
	// /metrics; nil when the relay is not running.
	turnStats func() TURNStats
	// untrustedProxy is set once a request arrives through a local reverse
	// proxy that TRUSTED_PROXY_CIDRS does not name; see watchProxyTrust.
	untrustedProxy atomic.Bool
}

// TURNStats is what the built-in TURN relay holds open at one moment.
type TURNStats struct {
	// Allocations is the number of relay allocations.
	Allocations int
	// TCPConnections and TLSConnections are the open TURN-over-TCP and
	// TURN-over-TLS connections.
	TCPConnections int
	TLSConnections int
	// QuotaRejections counts the allocations refused since startup because
	// their credential subject already held its quota.
	QuotaRejections uint64
	// AuthFailuresNoExpiry, AuthFailuresExpired and AuthFailuresIntegrity
	// count the requests refused since startup for their credential, by
	// reason; see turnserver.Stats.
	AuthFailuresNoExpiry  uint64
	AuthFailuresExpired   uint64
	AuthFailuresIntegrity uint64
	// PeerDenied counts the permissions refused since startup for a peer
	// that is not this server's SFU.
	PeerDenied uint64
}

// SetTURNStats makes /metrics report the built-in TURN relay's allocations and
// stream connections. Call it before the server starts serving; without it
// the samples are omitted.
func (s *Server) SetTURNStats(stats func() TURNStats) {
	s.turnStats = stats
}

// The probe bodies are constant, so they are encoded once here. Each equals
// what json.Encoder wrote for the map, including its trailing newline.
var (
	healthResponseBody = []byte("{\"status\":\"ok\"}\n")
	readyResponseBody  = []byte("{\"status\":\"ready\"}\n")
)

type participantPreviewRequest struct {
	Password string `json:"password"`
}

type participantPreviewEntry struct {
	Name string `json:"name"`
}

type participantPreviewResponse struct {
	Participants []participantPreviewEntry `json:"participants"`
}

func New(cfg config.Config, logger *slog.Logger) *Server {
	store, err := config.LoadStore(cfg, logger)
	if err != nil {
		// Keeping the file path here would let the next admin save overwrite
		// the operator's unreadable settings file, so the fallback store does
		// not persist.
		logger.Error("config_persistence_unavailable",
			"file", cfg.ConfigFile,
			"error", err,
			"effect", "admin changes will not be saved until the config file is fixed")
		unpersisted := cfg
		unpersisted.ConfigFile = ""
		store = config.NewStore(unpersisted)
	}
	warnAboutICEPortRange(logger, store.Snapshot())
	if cfg.AdminPassword == config.DefaultAdminPassword {
		logger.Warn("admin_password_is_default",
			"hint", "anyone who can reach /admin can sign in and change settings; set ADMIN_PASSWORD")
	}
	meetingState := meeting.New(store.Snapshot().MaxParticipants)
	hub := signaling.NewHub(meetingState, store, logger)
	app := &Server{hub: hub}
	roomPreviewLimiter := ratelimit.New(passwordFailuresPerMinute, passwordFailureBurst)
	adminLimiter := ratelimit.New(passwordFailuresPerMinute, passwordFailureBurst)
	var adminApplyMu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(healthResponseBody)
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		if !app.ready.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(readyResponseBody)
	})
	mux.HandleFunc("/config", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		cfg := store.Current()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			DefaultAudioBitrate     int      `json:"default_audio_bitrate"`
			DefaultCameraQuality    string   `json:"default_camera_quality"`
			DefaultScreenBitrate    int      `json:"default_screen_bitrate"`
			DefaultScreenFPS        int      `json:"default_screen_fps"`
			DefaultVideoBitrate     int      `json:"default_video_bitrate"`
			DefaultVideoCodec       string   `json:"default_video_codec"`
			DefaultVideoFPS         int      `json:"default_video_fps"`
			DefaultVideoQuality     string   `json:"default_video_quality"`
			MaxAudioBitrate         int      `json:"max_audio_bitrate"`
			MaxCameraQuality        string   `json:"max_camera_quality"`
			MaxParticipants         int      `json:"max_participants"`
			MaxScreenBitrate        int      `json:"max_screen_bitrate"`
			MaxScreenFPS            int      `json:"max_screen_fps"`
			MaxVideoBitrate         int      `json:"max_video_bitrate"`
			MaxVideoFPS             int      `json:"max_video_fps"`
			MaxVideoQuality         string   `json:"max_video_quality"`
			MeetingPasswordRequired bool     `json:"meeting_password_required"`
			RetainChatHistory       bool     `json:"retain_chat_history"`
			ScreenShareEnabled      bool     `json:"screen_share_enabled"`
			VideoCodecs             []string `json:"video_codecs"`
		}{
			DefaultAudioBitrate:     cfg.DefaultAudioBitrate,
			DefaultCameraQuality:    cfg.DefaultCameraQuality,
			DefaultScreenBitrate:    cfg.DefaultScreenBitrate,
			DefaultScreenFPS:        cfg.DefaultScreenFPS,
			DefaultVideoBitrate:     cfg.DefaultVideoBitrate,
			DefaultVideoCodec:       cfg.EffectiveDefaultVideoCodec(),
			DefaultVideoFPS:         cfg.DefaultVideoFPS,
			DefaultVideoQuality:     cfg.DefaultVideoQuality,
			MaxAudioBitrate:         cfg.MaxAudioBitrate,
			MaxCameraQuality:        cfg.MaxCameraQuality,
			MaxParticipants:         cfg.MaxParticipants,
			MaxScreenBitrate:        cfg.MaxScreenBitrate,
			MaxScreenFPS:            cfg.MaxScreenFPS,
			MaxVideoBitrate:         cfg.MaxVideoBitrate,
			MaxVideoFPS:             cfg.MaxVideoFPS,
			MaxVideoQuality:         cfg.EffectiveMaxVideoQuality(),
			MeetingPasswordRequired: cfg.MeetingPassword != "",
			RetainChatHistory:       cfg.RetainChatHistory,
			ScreenShareEnabled:      cfg.EnableScreenShare,
			VideoCodecs:             cfg.EffectiveVideoCodecs(),
		})
	})
	participantPreview := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var request participantPreviewRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeAPIJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
			return
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			writeAPIJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
			return
		}

		cfg := store.Current()
		clientIP := ratelimit.ClientIPWithTrustedProxyCIDRs(r, cfg.TrustedProxyCIDRs)
		passwordRequired := cfg.MeetingPassword != ""
		// The browser probes with an empty password on every page load; that
		// is not a guess, so it must not consume the failure budget.
		if passwordRequired && request.Password == "" {
			writeAPIJSON(w, http.StatusUnauthorized, map[string]string{"error": "password_required"})
			return
		}
		if passwordRequired && !roomPreviewLimiter.AllowAttempt(clientIP) {
			writeAPIJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too_many_attempts"})
			return
		}
		if !cfg.CheckMeetingPassword(request.Password) {
			if request.Password != "" {
				writeAPIJSON(w, http.StatusForbidden, map[string]string{"error": "invalid_password"})
				return
			}
			writeAPIJSON(w, http.StatusUnauthorized, map[string]string{"error": "password_required"})
			return
		}
		if passwordRequired {
			roomPreviewLimiter.RefundAttempt(clientIP)
		}

		active := meetingState.List()
		response := participantPreviewResponse{
			Participants: make([]participantPreviewEntry, 0, len(active)),
		}
		for _, participant := range active {
			response.Participants = append(response.Participants, participantPreviewEntry{Name: participant.Name})
		}
		writeAPIJSON(w, http.StatusOK, response)
	})
	mux.Handle("POST /room/participants", participantPreview)
	mux.HandleFunc("/room/participants", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		requireMethod(w, r, http.MethodPost)
	})
	mux.HandleFunc("/ice-config", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		cfg := store.Current()
		writeICEConfig(w, *cfg, browserICEServers(*cfg, time.Now(), ""))
	})
	mux.HandleFunc("/ice-config/credentials", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		const bearerPrefix = "Bearer "
		authorization := r.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, bearerPrefix) || strings.TrimSpace(strings.TrimPrefix(authorization, bearerPrefix)) == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimPrefix(authorization, bearerPrefix)
		if strings.TrimSpace(token) != token || !hub.ValidateActiveReconnectToken(token) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		cfg := store.Current()
		writeICEConfig(w, *cfg, browserICEServers(*cfg, time.Now(), token))
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodGet) {
			return
		}
		cfg := store.Current()
		snapshot := hub.Metrics().Snapshot()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		bufferPtr := metricsBufferPool.Get().(*[]byte)
		buf := (*bufferPtr)[:0]
		buf = appendMetric(buf, "slowmeet_active_participants", meetingState.Count())
		buf = appendMetric(buf, "slowmeet_peer_connections", snapshot.PeerConnections)
		// 1 once a request has come through a local proxy that
		// TRUSTED_PROXY_CIDRS does not trust.
		buf = appendMetric(buf, "slowmeet_trusted_proxy_misconfigured", boolMetric(app.untrustedProxy.Load()))
		if app.turnStats != nil {
			stats := app.turnStats()
			// One per relay candidate a browser (or a relay-only SFU peer)
			// currently holds; a rotating method holds several at a time.
			buf = appendMetric(buf, "slowmeet_turn_allocations", stats.Allocations)
			// Each transport's listener holds a limited number of connections
			// and makes further clients wait once it is full.
			buf = appendMetric(buf, `slowmeet_turn_stream_connections{transport="tcp"}`, stats.TCPConnections)
			buf = appendMetric(buf, `slowmeet_turn_stream_connections{transport="tls"}`, stats.TLSConnections)
			// Allocations refused because one participant's credential
			// already held as many as TURN_SERVER_ALLOCATION_QUOTA allows.
			buf = appendMetric(buf, "slowmeet_turn_quota_rejections_total", stats.QuotaRejections)
			// Requests refused for their credential, by a fixed set of
			// reasons: expired ones are Allocates with a credential older
			// than TURN_CREDENTIAL_TTL, integrity failures include
			// credentials made under another TURN_SHARED_SECRET.
			buf = appendMetric(buf, `slowmeet_turn_auth_failures_total{reason="no_expiry"}`, stats.AuthFailuresNoExpiry)
			buf = appendMetric(buf, `slowmeet_turn_auth_failures_total{reason="expired"}`, stats.AuthFailuresExpired)
			buf = appendMetric(buf, `slowmeet_turn_auth_failures_total{reason="integrity"}`, stats.AuthFailuresIntegrity)
			// Permissions refused for a peer other than the SFU. Browsers ask
			// for every remote candidate, so it can rise in ordinary calls.
			buf = appendMetric(buf, "slowmeet_turn_peer_denied_total", stats.PeerDenied)
		}
		buf = appendMetric(buf, "slowmeet_connection_failures_total", snapshot.ConnectionFailures)
		buf = appendMetric(buf, "slowmeet_reconnects_total", snapshot.Reconnects)
		buf = appendMetric(buf, `slowmeet_ice_restarts_total{reason="recovery"}`, snapshot.ICERestartsRecovery)
		buf = appendMetric(buf, `slowmeet_ice_restarts_total{reason="rotate"}`, snapshot.ICERestartsRotate)
		buf = appendMetric(buf, `slowmeet_ice_restarts_total{reason="switch"}`, snapshot.ICERestartsSwitch)
		buf = appendMetric(buf, "slowmeet_network_samples_total", snapshot.NetworkSamples)
		audioDrops := hub.AudioDrops()
		buf = appendMetric(buf, "slowmeet_audio_admission_drops_total", audioDrops.Admission)
		buf = appendMetric(buf, "slowmeet_audio_queue_overflow_drops_total", audioDrops.QueueOverflow)
		buf = appendMetric(buf, "slowmeet_audio_queue_expired_drops_total", audioDrops.QueueExpired)
		buf = appendMetric(buf, "slowmeet_audio_write_failures_total", audioDrops.WriteFailures)
		buf = appendMetric(buf, "slowmeet_audio_read_errors_total", audioDrops.ReadErrors)
		videoCodecs := hub.VideoCodecs()
		buf = appendMetric(buf, "slowmeet_video_codec_switches_total", videoCodecs.Switches)
		buf = appendMetric(buf, "slowmeet_video_subscriptions_withheld", videoCodecs.Withheld)
		for _, codec := range config.SupportedVideoCodecs() {
			buf = append(buf, `slowmeet_video_publications{codec=`...)
			buf = strconv.AppendQuote(buf, codec)
			buf = append(buf, `} `...)
			buf = appendMetricInteger(buf, videoCodecs.Publications[codec])
			buf = append(buf, '\n')
		}
		videoDrops := hub.VideoDrops()
		buf = appendMetric(buf, `slowmeet_video_frames_dropped_total{reason="queue_full"}`, videoDrops.FramesQueueFull)
		buf = appendMetric(buf, `slowmeet_video_frames_dropped_total{reason="fps_limit"}`, videoDrops.FramesFPSLimit)
		buf = appendMetric(buf, `slowmeet_video_frames_dropped_total{reason="too_large"}`, videoDrops.FramesTooLarge)
		buf = appendMetric(buf, `slowmeet_video_frames_dropped_total{reason="incomplete"}`, videoDrops.FramesIncomplete)
		buf = appendMetric(buf, "slowmeet_video_mailbox_drops_total", videoDrops.MailboxPackets)
		buf = appendMetric(buf, "slowmeet_video_mailbox_peak_packets", videoDrops.MailboxPeak)
		buf = appendMetric(buf, "slowmeet_video_keyframes_total", videoDrops.KeyFrames)
		buf = appendMetric(buf, "slowmeet_video_frame_queue_peak_frames", videoDrops.FrameQueuePeak)
		buf = appendMetric(buf, "slowmeet_video_frame_wait_max_ms", videoDrops.FrameWaitMax.Milliseconds())
		buf = appendMetric(buf, "slowmeet_video_read_errors_total", videoDrops.ReadErrors)
		relayed := hub.RTCPRelay()
		buf = appendMetric(buf, "slowmeet_rtcp_relayed_batches_total", relayed.Batches)
		buf = appendMetric(buf, "slowmeet_rtcp_forwarded_batches_total", relayed.ForwardedBatches)
		buf = appendMetric(buf, "slowmeet_rtcp_relayed_report_only_batches_total", relayed.ReportOnlyBatches)
		buf = appendMetric(buf, "slowmeet_rtcp_read_errors_total", relayed.ReadErrors)
		for _, entry := range []struct {
			kind  string
			count uint64
		}{
			{"pli", relayed.PLI}, {"fir", relayed.FIR}, {"nack", relayed.NACK},
			{"receiver_report", relayed.ReceiverReport}, {"sender_report", relayed.SenderReport},
			{"transport_cc", relayed.TransportCC}, {"remb", relayed.REMB}, {"other", relayed.Other},
		} {
			buf = append(buf, `slowmeet_rtcp_relayed_total{type=`...)
			buf = strconv.AppendQuote(buf, entry.kind)
			buf = append(buf, `} `...)
			buf = appendMetricInteger(buf, entry.count)
			buf = append(buf, '\n')
		}
		resends := hub.NackResends()
		for _, entry := range []struct {
			result string
			count  uint64
		}{{"sent", resends.Sent}, {"suppressed", resends.Suppressed}, {"refused", resends.Refused}, {"early", resends.Early}} {
			buf = append(buf, `slowmeet_nack_resends_total{result=`...)
			buf = strconv.AppendQuote(buf, entry.result)
			buf = append(buf, `} `...)
			buf = appendMetricInteger(buf, entry.count)
			buf = append(buf, '\n')
		}
		buf = appendMetric(buf, "slowmeet_network_sample_available", boolMetric(snapshot.HasNetworkSample))
		if snapshot.HasNetworkSample {
			buf = appendMetric(buf, "slowmeet_last_network_sample_timestamp_seconds", snapshot.LastNetworkSample)
		}
		if snapshot.HasRTT {
			buf = append(buf, "slowmeet_average_rtt_ms "...)
			buf = strconv.AppendFloat(buf, snapshot.AverageRTTMs, 'f', 1, 64)
			buf = append(buf, '\n')
			buf = appendMetric(buf, "slowmeet_last_rtt_ms", snapshot.LastRTTMs)
		}
		if snapshot.HasPacketLoss {
			buf = append(buf, "slowmeet_last_packet_loss_percent "...)
			buf = strconv.AppendFloat(buf, float64(snapshot.LastPacketLoss10)/10, 'f', 1, 64)
			buf = append(buf, '\n')
		}
		if snapshot.HasJitter {
			buf = appendMetric(buf, "slowmeet_last_jitter_ms", snapshot.LastJitterMs)
		}
		if snapshot.HasVideo {
			buf = appendMetric(buf, "slowmeet_last_video_kbps", snapshot.LastVideoKbps)
		}
		if snapshot.HasAudio {
			buf = appendMetric(buf, "slowmeet_last_audio_kbps", snapshot.LastAudioKbps)
		}
		buf = appendMetric(buf, "slowmeet_max_participants", cfg.MaxParticipants)
		buf = appendMetric(buf, "slowmeet_max_video_bitrate", cfg.MaxVideoBitrate)
		buf = appendMetric(buf, "slowmeet_max_audio_bitrate", cfg.MaxAudioBitrate)
		_, _ = w.Write(buf)
		if cap(buf) <= maxPooledMetricsBuffer {
			*bufferPtr = buf[:0]
			metricsBufferPool.Put(bufferPtr)
		}
	})
	mux.HandleFunc("/admin/config", func(w http.ResponseWriter, r *http.Request) {
		cfg := store.Current()
		if cfg.AdminPassword == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		clientIP := ratelimit.ClientIPWithTrustedProxyCIDRs(r, cfg.TrustedProxyCIDRs)
		if !adminLimiter.AllowAttempt(clientIP) {
			http.Error(w, "too many attempts", http.StatusTooManyRequests)
			return
		}
		if !store.CheckAdminPassword(r.Header.Get("X-Admin-Password")) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		adminLimiter.RefundAttempt(clientIP)
		switch r.Method {
		case http.MethodGet:
			writePublicConfig(w, store.Snapshot())
		case http.MethodPost:
			var update config.AdminUpdate
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&update); err != nil {
				http.Error(w, "invalid configuration", http.StatusBadRequest)
				return
			}
			var trailing any
			if err := decoder.Decode(&trailing); err != io.EOF {
				http.Error(w, "invalid configuration", http.StatusBadRequest)
				return
			}
			// Concurrent saves must apply in the order they update the store;
			// otherwise an older snapshot can be applied and broadcast last.
			adminApplyMu.Lock()
			if err := store.Update(update); err != nil {
				adminApplyMu.Unlock()
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			snapshot := store.Snapshot()
			meetingState.SetMaxParticipants(snapshot.MaxParticipants)
			hub.BroadcastConfig(snapshot)
			adminApplyMu.Unlock()
			// The admin page can raise MAX_PARTICIPANTS past what the ICE
			// port range holds; the save still applies.
			warnAboutICEPortRange(logger, snapshot)
			// A store without a config file keeps changes in memory only; say so
			// rather than implying the change survives a restart.
			writePublicConfigWithFields(w, snapshot, map[string]any{"persisted": store.Persists()})
		default:
			w.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	// Runtime profiling behind the /admin/config credential gate, so live
	// CPU/heap/goroutine profiles are reachable only by the authenticated
	// admin surface. The gate is fail-closed: with no admin password
	// configured, or the well-known default, profiling stays disabled. Profile generation itself costs
	// CPU while it runs, but only an authenticated admin can trigger it, and
	// the shared admin limiter bounds password guessing on this surface too.
	adminProfiling := func(target http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cfg := store.Current()
			if cfg.AdminPassword == "" || cfg.AdminPassword == config.DefaultAdminPassword {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			clientIP := ratelimit.ClientIPWithTrustedProxyCIDRs(r, cfg.TrustedProxyCIDRs)
			if !adminLimiter.AllowAttempt(clientIP) {
				http.Error(w, "too many attempts", http.StatusTooManyRequests)
				return
			}
			if !store.CheckAdminPassword(r.Header.Get("X-Admin-Password")) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			adminLimiter.RefundAttempt(clientIP)
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", http.MethodGet+", "+http.MethodHead)
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			target(w, r)
		}
	}
	mux.HandleFunc("/debug/pprof/", adminProfiling(pprof.Index))
	mux.HandleFunc("/debug/pprof/profile", adminProfiling(pprof.Profile))
	mux.HandleFunc("/debug/pprof/cmdline", adminProfiling(pprof.Cmdline))
	mux.HandleFunc("/debug/pprof/symbol", adminProfiling(pprof.Symbol))
	mux.HandleFunc("/debug/pprof/trace", adminProfiling(pprof.Trace))
	mux.Handle("/ws", hub)
	mux.Handle("/admin", http.RedirectHandler("/admin.html", http.StatusFound))
	mux.Handle("/", newStaticFileHandler(cfg.AppName))
	if cfg.TrustsEveryClient() {
		logger.Warn("trusted_proxy_trusts_everyone",
			"effect", "any client can choose its own rate-limit budget with X-Forwarded-For",
			"fix", "name only the proxy's address in TRUSTED_PROXY_CIDRS, such as 127.0.0.1/32,::1/128")
	}
	app.handler = withSecurityHeaders(withGzip(app.watchProxyTrust(mux, store, logger)))
	app.ready.Store(true)
	return app
}

// watchProxyTrust logs once, and flags on /metrics, a request that came
// through a local reverse proxy TRUSTED_PROXY_CIDRS does not name. Behind such
// a proxy every client's rate-limit key is the proxy's address, so a handful
// of wrong admin passwords from anyone locks the operator out, and nothing
// else says why. The forwarded header itself is never logged.
func (s *Server) watchProxyTrust(next http.Handler, store *config.Store, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.untrustedProxy.Load() && ratelimit.UntrustedForwarder(r, store.Current().TrustedProxyCIDRs) &&
			s.untrustedProxy.CompareAndSwap(false, true) {
			logger.Warn("trusted_proxy_not_configured",
				"peer", ratelimit.ClientIP(r),
				"effect", "every client behind this proxy shares one rate-limit budget",
				"fix", "set TRUSTED_PROXY_CIDRS to the proxy's address as peer shows it, such as 127.0.0.1/32,::1/128")
		}
		next.ServeHTTP(w, r)
	})
}

// staticAssets is the per-app-name view of the embedded web files: branded
// HTML, identity and gzip ETags, and the level-9 gzip variants. Its maps are
// never written after buildStaticAssets returns, so handlers share them.
type staticAssets struct {
	etags           map[string]string
	brandedHTML     map[string][]byte
	precompressed   map[string][]byte
	compressedEtags map[string]string
	// versions is each script's and stylesheet's content version, the v
	// parameter the pages request it with.
	versions map[string]string
	// indexCSP is the policy of index.html: the common one plus the hash of
	// its one inline script.
	indexCSP string
}

// assetVersionLength is the length of the hexadecimal content version.
const assetVersionLength = 16

// pageAssetPattern matches the addresses of the pages' own scripts and
// stylesheets.
var pageAssetPattern = regexp.MustCompile(`(?:src|href)="(/(?:js|css)/[^"?]+)"`)

// assetVersions hashes every embedded script and stylesheet.
func assetVersions() (map[string]string, error) {
	versions := make(map[string]string)
	err := fs.WalkDir(webassets.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !(strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".css")) {
			return err
		}
		contents, err := fs.ReadFile(webassets.Files, name)
		if err != nil {
			return err
		}
		versions["/"+name] = fmt.Sprintf("%x", sha256.Sum256(contents))[:assetVersionLength]
		return nil
	})
	return versions, err
}

// versionPageAssets adds the content version to the page's script and
// stylesheet addresses, so a browser may keep each file for good and a
// return visit needs only the page itself from the network.
func versionPageAssets(page string, versions map[string]string) string {
	return pageAssetPattern.ReplaceAllStringFunc(page, func(attribute string) string {
		path := pageAssetPattern.FindStringSubmatch(attribute)[1]
		version, ok := versions[path]
		if !ok {
			return attribute
		}
		return strings.TrimSuffix(attribute, `"`) + "?v=" + version + `"`
	})
}

// catalogVersions lists the page-language catalogs' versions for i18n.js,
// which requests them itself.
func catalogVersions(versions map[string]string) string {
	var list []string
	for path, version := range versions {
		if code, ok := strings.CutPrefix(path, "/js/i18n/"); ok {
			list = append(list, strings.TrimSuffix(code, ".js")+"="+version)
		}
	}
	slices.Sort(list)
	return strings.Join(list, " ")
}

var (
	staticAssetsMu    sync.Mutex
	staticAssetsCache = make(map[string]*staticAssets)
)

// loadStaticAssets builds the assets for appName once per process. The
// embedded files never change, and level-9 gzip of every asset is costly
// enough that rebuilding it for each handler (every test server) dominated
// the package's test time.
func loadStaticAssets(appName string) *staticAssets {
	staticAssetsMu.Lock()
	defer staticAssetsMu.Unlock()
	if assets, ok := staticAssetsCache[appName]; ok {
		return assets
	}
	assets := buildStaticAssets(appName)
	staticAssetsCache[appName] = assets
	return assets
}

// appInitial is the meeting header's mark: the app name's first letter or
// digit, upper-cased.
func appInitial(appName string) string {
	for _, r := range appName {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return ""
}

func buildStaticAssets(appName string) *staticAssets {
	versions, err := assetVersions()
	if err != nil {
		panic(fmt.Sprintf("version embedded static assets: %v", err))
	}
	watchdog, err := fs.ReadFile(webassets.Files, "js/load-watchdog.js")
	if err != nil {
		panic(fmt.Sprintf("read the load watchdog: %v", err))
	}
	watchdogHash := sha256.Sum256(watchdog)
	branding := strings.NewReplacer(
		"{{LOAD_WATCHDOG}}", string(watchdog),
		"{{CATALOG_VERSIONS}}", catalogVersions(versions),
		"{{APP_NAME}}", html.EscapeString(appName),
		"{{APP_INITIAL}}", html.EscapeString(appInitial(appName)),
	)
	etags := make(map[string]string)
	brandedHTML := make(map[string][]byte)
	// precompressed holds level-9 gzip variants built once at startup: cold
	// page loads get the smallest representation without per-request CPU, and
	// the bytes can never drift from the asset they were built from.
	precompressed := make(map[string][]byte)
	compressedEtags := make(map[string]string)
	var gzipper staticGzipper
	err = fs.WalkDir(webassets.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		contents, err := fs.ReadFile(webassets.Files, name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".html") {
			contents = []byte(branding.Replace(versionPageAssets(string(contents), versions)))
			brandedHTML["/"+name] = contents
			if name == "index.html" {
				brandedHTML["/"] = contents
			}
		}
		etag := fmt.Sprintf("\"%x\"", sha256.Sum256(contents))
		etags["/"+name] = etag
		if name == "index.html" {
			etags["/"] = etag
		}
		if compressed, ok := gzipper.compress(contents); ok {
			key := "/" + name
			precompressed[key] = compressed
			compressedEtags[key] = fmt.Sprintf("\"%x-gz\"", sha256.Sum256(compressed))
			if name == "index.html" {
				precompressed["/"] = compressed
				compressedEtags["/"] = compressedEtags[key]
			}
		}
		return nil
	})
	if err != nil {
		panic(fmt.Sprintf("prepare embedded static assets: %v", err))
	}
	return &staticAssets{
		etags:           etags,
		brandedHTML:     brandedHTML,
		precompressed:   precompressed,
		compressedEtags: compressedEtags,
		versions:        versions,
		indexCSP:        contentSecurityPolicy(" 'sha256-" + base64.StdEncoding.EncodeToString(watchdogHash[:]) + "'"),
	}
}

func newStaticFileHandler(appName string) http.Handler {
	assets := loadStaticAssets(cmp.Or(appName, "SlowMeet"))
	etags, brandedHTML := assets.etags, assets.brandedHTML
	precompressed, compressedEtags := assets.precompressed, assets.compressedEtags
	staticFiles := http.FileServer(http.FS(webassets.Files))

	// servePrecompressed writes the gzip variant for a compressible asset.
	// The ETag identifies the compressed representation, so identity and gzip
	// caches never mix. Range requests fall back to the identity path, where
	// byte semantics are simplest.
	servePrecompressed := func(w http.ResponseWriter, r *http.Request, key, cacheControl string) bool {
		compressed, ok := precompressed[key]
		if !ok || r.Header.Get("Range") != "" || !acceptsGzip(r) {
			return false
		}
		etag := compressedEtags[key]
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", cacheControl)
		if matchesETag(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return true
		}
		// ServeContent derives the Content-Type from the asset name; the root
		// path has no extension to read, and an empty name makes it sniff the
		// gzip body as "application/x-gzip" — which nosniff turns into a
		// browser download instead of a rendered page.
		name := strings.TrimPrefix(key, "/")
		if name == "" {
			name = "index.html"
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(compressed))
		return true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := brandedHTML[r.URL.Path]; ok {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", http.MethodGet+", "+http.MethodHead)
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if r.URL.Path != "/admin.html" {
				w.Header().Set("Content-Security-Policy", assets.indexCSP)
			}
			if servePrecompressed(w, r, r.URL.Path, "no-cache") {
				return
			}
			etag := etags[r.URL.Path]
			w.Header().Set("ETag", etag)
			w.Header().Set("Cache-Control", "no-cache")
			if matchesETag(r.Header.Get("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			name := strings.TrimPrefix(r.URL.Path, "/")
			if name == "" {
				name = "index.html"
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(brandedHTML[r.URL.Path]))
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if _, ok := etags[r.URL.Path]; ok {
				cacheControl := "public, max-age=0, must-revalidate"
				if strings.HasSuffix(r.URL.Path, ".html") || r.URL.Path == "/" {
					cacheControl = "no-cache"
				}
				// The address names exactly these bytes. A page from before
				// an update asks for a version this server no longer has: it
				// gets the current file, but may not keep it under that name.
				if version, ok := assets.versions[r.URL.Path]; ok && r.URL.RawQuery == "v="+version {
					cacheControl = "public, max-age=31536000, immutable"
				}
				if servePrecompressed(w, r, r.URL.Path, cacheControl) {
					return
				}
				w.Header().Set("ETag", etags[r.URL.Path])
				w.Header().Set("Cache-Control", cacheControl)
				if matchesETag(r.Header.Get("If-None-Match"), etags[r.URL.Path]) {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
		}
		staticFiles.ServeHTTP(w, r)
	})
}

// staticGzipper encodes the embedded assets one after another with a single
// level-9 writer and output buffer. Such a writer carries close to a megabyte
// of state, and one per asset left about 39 MB of garbage behind at every
// start, for the first collections to clear inside the container's memory
// limit. Reset returns the writer to the state of a new one, so the bytes are
// those a writer per asset produces
// (TestPrecompressedAssetsMatchAFreshWriter).
type staticGzipper struct {
	writer *gzip.Writer
	buf    bytes.Buffer
}

// compress returns the level-9 gzip encoding of data when it is actually
// smaller; tiny assets (like the 189-byte SVG favicon) are served identity.
// The result is a copy of exactly its length: it is kept for the life of the
// process, and the shared buffer's spare capacity must not be kept with it.
func (g *staticGzipper) compress(data []byte) ([]byte, bool) {
	g.buf.Reset()
	if g.writer == nil {
		writer, err := gzip.NewWriterLevel(&g.buf, gzip.BestCompression)
		if err != nil {
			return nil, false
		}
		g.writer = writer
	} else {
		g.writer.Reset(&g.buf)
	}
	if _, err := g.writer.Write(data); err != nil {
		return nil, false
	}
	if err := g.writer.Close(); err != nil {
		return nil, false
	}
	if g.buf.Len() < len(data) {
		compressed := make([]byte, g.buf.Len())
		copy(compressed, g.buf.Bytes())
		return compressed, true
	}
	return nil, false
}

func matchesETag(header, etag string) bool {
	for rest := header; ; {
		candidate, tail, more := strings.Cut(rest, ",")
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
		if !more {
			return false
		}
		rest = tail
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) Close() {
	s.ready.Store(false)
	s.hub.Close()
}

// publicConfigBody is the configuration returned to admin clients. Its fields
// are declared in JSON key order, which is the order encoding/json writes.
type publicConfigBody struct {
	DefaultAudioBitrate      int      `json:"default_audio_bitrate"`
	DefaultCameraQuality     string   `json:"default_camera_quality"`
	DefaultScreenBitrate     int      `json:"default_screen_bitrate"`
	DefaultScreenFPS         int      `json:"default_screen_fps"`
	DefaultVideoBitrate      int      `json:"default_video_bitrate"`
	DefaultVideoCodec        string   `json:"default_video_codec"`
	DefaultVideoFPS          int      `json:"default_video_fps"`
	DefaultVideoQuality      string   `json:"default_video_quality"`
	EnabledConnectionMethods []string `json:"enabled_connection_methods"`
	MaxAudioBitrate          int      `json:"max_audio_bitrate"`
	MaxCameraQuality         string   `json:"max_camera_quality"`
	MaxParticipants          int      `json:"max_participants"`
	MaxScreenBitrate         int      `json:"max_screen_bitrate"`
	MaxScreenFPS             int      `json:"max_screen_fps"`
	MaxVideoBitrate          int      `json:"max_video_bitrate"`
	MaxVideoFPS              int      `json:"max_video_fps"`
	MaxVideoQuality          string   `json:"max_video_quality"`
	RetainChatHistory        bool     `json:"retain_chat_history"`
	ScreenShareEnabled       bool     `json:"screen_share_enabled"`
	VideoCodecs              []string `json:"video_codecs"`
}

func newPublicConfigBody(cfg config.Config) publicConfigBody {
	return publicConfigBody{
		DefaultAudioBitrate:      cfg.DefaultAudioBitrate,
		DefaultCameraQuality:     cfg.DefaultCameraQuality,
		DefaultScreenBitrate:     cfg.DefaultScreenBitrate,
		DefaultScreenFPS:         cfg.DefaultScreenFPS,
		DefaultVideoBitrate:      cfg.DefaultVideoBitrate,
		DefaultVideoCodec:        cfg.EffectiveDefaultVideoCodec(),
		DefaultVideoFPS:          cfg.DefaultVideoFPS,
		DefaultVideoQuality:      cfg.DefaultVideoQuality,
		EnabledConnectionMethods: cfg.EffectiveEnabledConnectionMethods(),
		MaxAudioBitrate:          cfg.MaxAudioBitrate,
		MaxCameraQuality:         cfg.MaxCameraQuality,
		MaxParticipants:          cfg.MaxParticipants,
		MaxScreenBitrate:         cfg.MaxScreenBitrate,
		MaxScreenFPS:             cfg.MaxScreenFPS,
		MaxVideoBitrate:          cfg.MaxVideoBitrate,
		MaxVideoFPS:              cfg.MaxVideoFPS,
		MaxVideoQuality:          cfg.EffectiveMaxVideoQuality(),
		RetainChatHistory:        cfg.RetainChatHistory,
		ScreenShareEnabled:       cfg.EnableScreenShare,
		VideoCodecs:              cfg.EffectiveVideoCodecs(),
	}
}

func writePublicConfig(w http.ResponseWriter, cfg config.Config) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(newPublicConfigBody(cfg))
}

// warnAboutICEPortRange logs when ICE_UDP_PORT_MIN-ICE_UDP_PORT_MAX is
// smaller than a full room can need (config.ICEUDPPortsNeeded). Without a
// free port pion/ice logs only a warning and skips the candidate, so a
// participant who joins then may get no direct candidate at all.
func warnAboutICEPortRange(logger *slog.Logger, cfg config.Config) {
	ports, needed := cfg.ICEUDPPortsNeeded()
	if needed <= ports {
		return
	}
	logger.Warn("ice_udp_port_range_small",
		"ice_udp_ports", ports, "max_participants", cfg.MaxParticipants,
		"stun_servers", len(cfg.ServerSTUNURLs()), "needed", needed,
		"hint", "a full room reconnecting or restarting ICE can need more ports than "+
			"ICE_UDP_PORT_MIN-ICE_UDP_PORT_MAX holds; widen the range or lower MAX_PARTICIPANTS")
}

// writePublicConfigWithFields writes the public configuration plus extra
// top-level fields, such as the persistence flag on admin saves. The extra
// keys are dynamic, so this path stays a map; keep its keys in step with
// publicConfigBody.
func writePublicConfigWithFields(w http.ResponseWriter, cfg config.Config, extra map[string]any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	fields := map[string]any{
		"max_participants": cfg.MaxParticipants, "max_video_bitrate": cfg.MaxVideoBitrate,
		"default_video_quality": cfg.DefaultVideoQuality,
		"video_codecs":          cfg.EffectiveVideoCodecs(),
		"default_video_codec":   cfg.EffectiveDefaultVideoCodec(),
		"max_video_quality":     cfg.EffectiveMaxVideoQuality(),
		"default_video_fps":     cfg.DefaultVideoFPS, "default_audio_bitrate": cfg.DefaultAudioBitrate,
		"max_video_fps": cfg.MaxVideoFPS, "max_audio_bitrate": cfg.MaxAudioBitrate,
		"max_camera_quality":         cfg.MaxCameraQuality,
		"default_camera_quality":     cfg.DefaultCameraQuality,
		"default_video_bitrate":      cfg.DefaultVideoBitrate,
		"max_screen_fps":             cfg.MaxScreenFPS,
		"default_screen_fps":         cfg.DefaultScreenFPS,
		"max_screen_bitrate":         cfg.MaxScreenBitrate,
		"default_screen_bitrate":     cfg.DefaultScreenBitrate,
		"screen_share_enabled":       cfg.EnableScreenShare,
		"retain_chat_history":        cfg.RetainChatHistory,
		"enabled_connection_methods": cfg.EffectiveEnabledConnectionMethods(),
	}
	for key, value := range extra {
		fields[key] = value
	}
	_ = json.NewEncoder(w).Encode(fields)
}

type browserConnectionMethod struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Enabled      bool   `json:"enabled"`
	Available    bool   `json:"available"`
	AdminEnabled bool   `json:"admin_enabled"`
	Reason       string `json:"reason,omitempty"`
}

func browserConnectionMethods(cfg config.Config, servers []browserICEServer) []browserConnectionMethod {
	enabled := make(map[string]bool)
	configuredTURN := make(map[string]bool)
	for _, id := range cfg.EffectiveEnabledConnectionMethods() {
		enabled[id] = true
	}
	for _, rawURL := range cfg.EffectiveTURNURLs() {
		if id := turnConnectionMethod(rawURL); id != "" {
			configuredTURN[id] = true
		}
	}
	available := map[string]bool{"direct": cfg.ICETransportPolicy != "relay"}
	for _, server := range servers {
		for _, rawURL := range server.URLs {
			if id := turnConnectionMethod(rawURL); id != "" {
				available[id] = true
			}
		}
	}
	methods := []browserConnectionMethod{
		{ID: "auto", Label: "Automatic", Enabled: true, Available: true, AdminEnabled: true},
		{ID: "direct", Label: "Direct", Available: available["direct"], AdminEnabled: enabled["direct"]},
		{ID: "turn-udp", Label: "TURN over UDP", Available: available["turn-udp"], AdminEnabled: enabled["turn-udp"]},
		{ID: "turn-tcp", Label: "TURN over TCP", Available: available["turn-tcp"], AdminEnabled: enabled["turn-tcp"]},
		{ID: "turn-tls", Label: "TURN over TLS", Available: available["turn-tls"], AdminEnabled: enabled["turn-tls"]},
		{ID: "turn-tcp-rotate", Label: "TURN over TCP (rotating)", AdminEnabled: enabled["turn-tcp-rotate"]},
		{ID: "turn-tls-rotate", Label: "TURN over TLS (rotating)", AdminEnabled: enabled["turn-tls-rotate"]},
	}
	// A rotating method is its base TURN method plus periodic relay rotation
	// in the browser, so it needs both the base URLs and a rotation interval.
	rotationEnabled := cfg.TURNTCPRotateInterval > 0
	rotationOff := make(map[string]bool)
	for i := range methods {
		base := config.RotatingConnectionMethodBase(methods[i].ID)
		if base == "" {
			continue
		}
		methods[i].Available = available[base] && rotationEnabled
		configuredTURN[methods[i].ID] = configuredTURN[base]
		rotationOff[methods[i].ID] = available[base] && !rotationEnabled
	}
	for i := range methods {
		method := &methods[i]
		method.Enabled = method.Enabled || (method.Available && method.AdminEnabled)
		if method.ID == "auto" || method.Enabled {
			continue
		}
		switch {
		case !method.Available:
			method.Reason = "Not configured on this server"
			if configuredTURN[method.ID] {
				method.Reason = "TURN credentials are unavailable"
			}
			if rotationOff[method.ID] {
				method.Reason = "Relay rotation is disabled on this server"
			}
			if method.ID == "direct" && cfg.ICETransportPolicy == "relay" {
				method.Reason = "Disabled by the server ICE policy"
			}
		case !method.AdminEnabled:
			method.Reason = "Disabled by the administrator"
		}
	}
	return methods
}

func turnConnectionMethod(raw string) string {
	address, query, hasQuery := strings.Cut(raw, "?")
	address = strings.ToLower(address)
	if strings.HasPrefix(address, "turns:") {
		return "turn-tls"
	}
	if !strings.HasPrefix(address, "turn:") {
		return ""
	}
	transport := "udp"
	if hasQuery {
		for {
			var parameter string
			var more bool
			parameter, query, more = strings.Cut(query, "&")
			if key, value, found := strings.Cut(parameter, "="); found && strings.EqualFold(key, "transport") {
				transport = strings.ToLower(value)
			}
			if !more {
				break
			}
		}
	}
	switch transport {
	case "udp":
		return "turn-udp"
	case "tcp":
		return "turn-tcp"
	default:
		return ""
	}
}

type browserICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// browserICEServers lists the ICE servers a browser is given. session is the
// reconnect token of the admitted session the TURN credentials are issued to;
// empty leaves the credentials out.
func browserICEServers(cfg config.Config, now time.Time, session string) []browserICEServer {
	servers := make([]browserICEServer, 0, len(cfg.STUNServers)+1)
	for _, server := range cfg.STUNServers {
		servers = append(servers, browserICEServer{URLs: []string{server}})
	}
	turnURLs := cfg.EffectiveTURNURLs()
	if len(turnURLs) == 0 {
		return servers
	}
	// Each session has a subject of its own, which the built-in relay counts
	// allocations by.
	username, credential, ok := cfg.TURNCredentials(cfg.BrowserTURNSubject(session), now)
	if !ok {
		return servers
	}
	turnServer := browserICEServer{URLs: turnURLs}
	if session != "" {
		turnServer.Username = username
		turnServer.Credential = credential
	}
	return append(servers, turnServer)
}

func writeICEConfig(w http.ResponseWriter, cfg config.Config, iceServers []browserICEServer) {
	iceTransportPolicy := cfg.ICETransportPolicy
	if iceTransportPolicy == "" {
		iceTransportPolicy = "all"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		ConnectionMethods    []browserConnectionMethod `json:"connection_methods"`
		ICEServers           []browserICEServer        `json:"ice_servers"`
		ICETransportPolicy   string                    `json:"ice_transport_policy"`
		OpusDTXEnabled       bool                      `json:"opus_dtx_enabled"`
		SimulcastEnabled     bool                      `json:"simulcast_enabled"`
		TURNTCPRotateSeconds int                       `json:"turn_tcp_rotate_seconds"`
	}{
		ConnectionMethods:  browserConnectionMethods(cfg, iceServers),
		ICEServers:         iceServers,
		ICETransportPolicy: iceTransportPolicy,
		// The server's default for Opus DTX; each participant can override
		// it for their own audio in Settings.
		OpusDTXEnabled:   cfg.OpusDTXEnabled,
		SimulcastEnabled: cfg.SimulcastEnabled,
		// Whole seconds between relay-rotation ICE restarts on TURN/TCP and
		// TURN/TLS paths; 0 disables rotation in the browser.
		TURNTCPRotateSeconds: int(cfg.TURNTCPRotateInterval / time.Second),
	})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	// HEAD is allowed wherever GET is: monitors probe the health endpoints
	// with it, and net/http strips the body automatically.
	if r.Method == method || (method == http.MethodGet && r.Method == http.MethodHead) {
		return true
	}
	w.Header().Set("Allow", method)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

func writeAPIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func boolMetric(value bool) int {
	if value {
		return 1
	}
	return 0
}

// maxPooledMetricsBuffer bounds the size of a /metrics buffer kept for reuse.
const maxPooledMetricsBuffer = 64 << 10

// metricsBufferPool reuses /metrics response buffers across scrapes.
var metricsBufferPool = sync.Pool{New: func() any {
	buf := make([]byte, 0, 8<<10)
	return &buf
}}

type metricInteger interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// appendMetricInteger appends v in base 10, as fmt's %d would.
func appendMetricInteger[T metricInteger](buf []byte, v T) []byte {
	if v < 0 {
		return strconv.AppendInt(buf, int64(v), 10)
	}
	return strconv.AppendUint(buf, uint64(v), 10)
}

// appendMetric appends one "name value" exposition line.
func appendMetric[T metricInteger](buf []byte, name string, v T) []byte {
	buf = append(buf, name...)
	buf = append(buf, ' ')
	buf = appendMetricInteger(buf, v)
	return append(buf, '\n')
}

// contentSecurityPolicy is the policy of every response; extraScriptSources
// is appended to script-src.
func contentSecurityPolicy(extraScriptSources string) string {
	return "default-src 'self'; script-src 'self'" + extraScriptSources + "; style-src 'self'; " +
		"connect-src 'self'; media-src 'self' blob:; img-src 'self' data:; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}

func withSecurityHeaders(next http.Handler) http.Handler {
	policy := contentSecurityPolicy("")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("Permissions-Policy", "camera=(self), microphone=(self), display-capture=(self)")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// gzipWriterPool keeps the per-response compression buffers reusable; page
// load traffic bursts heavily and every asset request would otherwise
// allocate one.
var gzipWriterPool = sync.Pool{
	New: func() any {
		writer, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return writer
	},
}

// withGzip compresses compressible responses for clients that accept it. The
// embedded assets are several hundred kilobytes of JavaScript and CSS;
// shipping them uncompressed dominates a cold page load. WebSocket upgrades
// are skipped (the connection is hijacked after the handshake), as are range
// requests, where a re-encoded body would break byte semantics.
func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !acceptsGzip(r) || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		// The compressor is only taken from the pool once a response is known to
		// carry a compressed body, so uncompressed responses never emit a gzip
		// stream of their own.
		wrapped := &gzipResponseWriter{ResponseWriter: w}
		defer wrapped.finish()
		next.ServeHTTP(wrapped, r)
	})
}

func acceptsGzip(r *http.Request) bool {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for rest := r.Header.Get("Accept-Encoding"); ; {
		candidate, tail, more := strings.Cut(rest, ",")
		encoding, params, _ := strings.Cut(strings.TrimSpace(strings.ToLower(candidate)), ";")
		if strings.TrimSpace(encoding) == "gzip" {
			if q, found := strings.CutPrefix(strings.TrimSpace(params), "q="); found {
				return parseFloatSafe(q) > 0
			}
			return true
		}
		if !more {
			return false
		}
		rest = tail
	}
}

func parseFloatSafe(value string) float64 {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 1
	}
	return parsed
}

func compressibleContentType(contentType string) bool {
	contentType = strings.ToLower(contentType)
	if before, _, found := strings.Cut(contentType, ";"); found {
		contentType = strings.TrimSpace(before)
	}
	if strings.HasPrefix(contentType, "text/") {
		return true
	}
	switch contentType {
	case "application/javascript", "application/json", "image/svg+xml":
		return true
	default:
		return false
	}
}

// gzipResponseWriter decides at WriteHeader time whether the response body is
// worth compressing, based on the handler's Content-Type.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	enabled     bool
	wroteHeader bool
}

// finish terminates the compressed stream, if one was started, and returns
// the compressor to the pool. Responses that were never compressed have no
// stream to close, so nothing is written to them.
func (g *gzipResponseWriter) finish() {
	if g.gz == nil {
		return
	}
	_ = g.gz.Close()
	g.gz.Reset(io.Discard)
	gzipWriterPool.Put(g.gz)
	g.gz = nil
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	// A handler that already chose an encoding (the precompressed static
	// assets) must not be compressed a second time.
	if g.Header().Get("Content-Encoding") == "" && compressibleContentType(g.Header().Get("Content-Type")) {
		g.enabled = true
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
		// A strong ETag names the identity bytes only; the gzip form is a
		// different representation (RFC 9110 8.8.3), so weaken it.
		if etag := g.Header().Get("ETag"); strings.HasPrefix(etag, `"`) {
			g.Header().Set("ETag", "W/"+etag)
		}
	} else {
		g.enabled = false
	}
	// Bodyless statuses must not receive any bytes, so no compressor is
	// started for them even when the headers were marked gzip.
	if g.enabled && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified {
		g.gz = gzipWriterPool.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(payload []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.gz != nil {
		return g.gz.Write(payload)
	}
	return g.ResponseWriter.Write(payload)
}

// Flush pushes compressed bytes through so streamed responses are not
// buffered by the compressor. A flush before any write commits the status
// first, so the encoding decision is made from the handler's headers.
func (g *gzipResponseWriter) Flush() {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if flusher, ok := g.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer for
// handlers that need deadline or hijack control.
func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func NewLogger(level string) *slog.Logger {
	var logLevel slog.Level
	if level == "debug" {
		logLevel = slog.LevelDebug
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel}))
}
