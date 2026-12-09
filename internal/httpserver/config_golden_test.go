package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
)

type goldenBody struct {
	contentType string
	body        string
}

// goldenConfigs returns named configurations whose config responses are
// deterministic: TURN credentials are only compared through writeICEConfig
// with a fixed clock.
func goldenConfigs(t testing.TB) map[string]config.Config {
	t.Helper()
	base := testConfig(t)

	stun := base
	stun.STUNServers = []string{"stun:stun.example.test:3478"}

	turnNoSecret := base
	turnNoSecret.TURNURLs = []string{"turn:turn.example.test:3478"}

	codecsAndMethods := base
	codecsAndMethods.VideoCodecs = []string{"vp9", "h264"}
	codecsAndMethods.DefaultVideoCodec = "vp9"
	codecsAndMethods.EnabledConnectionMethods = []string{"direct", "turn-tcp-rotate"}
	codecsAndMethods.TURNURLs = []string{"turn:turn.example.test:3478"}
	codecsAndMethods.TURNTCPRotateInterval = 90 * time.Second
	codecsAndMethods.SimulcastEnabled = true
	codecsAndMethods.OpusDTXEnabled = true
	codecsAndMethods.MeetingPassword = "room-secret"
	codecsAndMethods.RetainChatHistory = true

	turnRelayCreds := base
	turnRelayCreds.STUNServers = []string{"stun:stun.example.test:3478"}
	turnRelayCreds.TURNURLs = []string{"turn:turn.example.test:3478"}
	turnRelayCreds.TURNSharedSecret = "golden-shared-secret"
	turnRelayCreds.TURNCredentialTTL = time.Hour
	turnRelayCreds.ICETransportPolicy = "relay"

	return map[string]config.Config{
		"default":          base,
		"stun":             stun,
		"turn_no_secret":   turnNoSecret,
		"codecs_methods":   codecsAndMethods,
		"turn_relay_creds": turnRelayCreds,
	}
}

// TestGoldenConfigResponses pins the exact bytes and Content-Type of the
// config endpoints so that changing how they are encoded is observable.
func TestGoldenConfigResponses(t *testing.T) {
	want := map[string]goldenBody{
		"default /config":                             {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"meeting_password_required\":false,\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"default /ice-config":                         {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[],\"ice_transport_policy\":\"all\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"default /admin/config":                       {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-udp\",\"turn-tcp\",\"turn-tls\",\"turn-tcp-rotate\",\"turn-tls-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"stun /config":                                {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"meeting_password_required\":false,\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"stun /ice-config":                            {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[{\"urls\":[\"stun:stun.example.test:3478\"]}],\"ice_transport_policy\":\"all\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"stun /admin/config":                          {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-udp\",\"turn-tcp\",\"turn-tls\",\"turn-tcp-rotate\",\"turn-tls-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"turn_no_secret /config":                      {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"meeting_password_required\":false,\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"turn_no_secret /ice-config":                  {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"TURN credentials are unavailable\"},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[],\"ice_transport_policy\":\"all\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"turn_no_secret /admin/config":                {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-udp\",\"turn-tcp\",\"turn-tls\",\"turn-tcp-rotate\",\"turn-tls-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"codecs_methods /config":                      {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"vp9\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"meeting_password_required\":true,\"retain_chat_history\":true,\"screen_share_enabled\":true,\"video_codecs\":[\"vp9\",\"h264\"]}\n"},
		"codecs_methods /ice-config":                  {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":false,\"available\":false,\"admin_enabled\":false,\"reason\":\"TURN credentials are unavailable\"},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":false,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":false,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":false,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[],\"ice_transport_policy\":\"all\",\"opus_dtx_enabled\":true,\"simulcast_enabled\":true,\"turn_tcp_rotate_seconds\":90}\n"},
		"codecs_methods /admin/config":                {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"vp9\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-tcp-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"retain_chat_history\":true,\"screen_share_enabled\":true,\"video_codecs\":[\"vp9\",\"h264\"]}\n"},
		"turn_relay_creds /config":                    {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"meeting_password_required\":false,\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"turn_relay_creds /ice-config":                {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Disabled by the server ICE policy\"},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[{\"urls\":[\"stun:stun.example.test:3478\"]},{\"urls\":[\"turn:turn.example.test:3478\"]}],\"ice_transport_policy\":\"relay\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"turn_relay_creds /admin/config":              {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-udp\",\"turn-tcp\",\"turn-tls\",\"turn-tcp-rotate\",\"turn-tls-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":5,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
		"turn_relay_creds writeICEConfig credentials": {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Disabled by the server ICE policy\"},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[{\"urls\":[\"stun:stun.example.test:3478\"]},{\"urls\":[\"turn:turn.example.test:3478\"],\"username\":\"1767326645:browser-yordGARwTfPZY0vQ\",\"credential\":\"iMpF14Oj2ZZ/6j2oSSi8JHvo5Lc=\"}],\"ice_transport_policy\":\"relay\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"turn_relay_creds writeICEConfig anonymous":   {"application/json", "{\"connection_methods\":[{\"id\":\"auto\",\"label\":\"Automatic\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"direct\",\"label\":\"Direct\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Disabled by the server ICE policy\"},{\"id\":\"turn-udp\",\"label\":\"TURN over UDP\",\"enabled\":true,\"available\":true,\"admin_enabled\":true},{\"id\":\"turn-tcp\",\"label\":\"TURN over TCP\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls\",\"label\":\"TURN over TLS\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tcp-rotate\",\"label\":\"TURN over TCP (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"},{\"id\":\"turn-tls-rotate\",\"label\":\"TURN over TLS (rotating)\",\"enabled\":false,\"available\":false,\"admin_enabled\":true,\"reason\":\"Not configured on this server\"}],\"ice_servers\":[{\"urls\":[\"stun:stun.example.test:3478\"]},{\"urls\":[\"turn:turn.example.test:3478\"]}],\"ice_transport_policy\":\"relay\",\"opus_dtx_enabled\":false,\"simulcast_enabled\":false,\"turn_tcp_rotate_seconds\":0}\n"},
		"default POST /admin/config":                  {"application/json", "{\"default_audio_bitrate\":32000,\"default_camera_quality\":\"360p\",\"default_screen_bitrate\":0,\"default_screen_fps\":0,\"default_video_bitrate\":0,\"default_video_codec\":\"av1\",\"default_video_fps\":15,\"default_video_quality\":\"low\",\"enabled_connection_methods\":[\"direct\",\"turn-udp\",\"turn-tcp\",\"turn-tls\",\"turn-tcp-rotate\",\"turn-tls-rotate\"],\"max_audio_bitrate\":64000,\"max_camera_quality\":\"1080p\",\"max_participants\":3,\"max_screen_bitrate\":3000000,\"max_screen_fps\":30,\"max_video_bitrate\":500000,\"max_video_fps\":30,\"max_video_quality\":\"ultra\",\"persisted\":true,\"retain_chat_history\":false,\"screen_share_enabled\":true,\"video_codecs\":[\"av1\",\"vp9\",\"vp8\",\"h264\"]}\n"},
	}

	got := make(map[string]goldenBody, len(want))
	record := func(key string, response *httptest.ResponseRecorder) {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", key, response.Code, response.Body.String())
		}
		got[key] = goldenBody{response.Header().Get("Content-Type"), response.Body.String()}
	}

	configs := goldenConfigs(t)
	for name, cfg := range configs {
		app := New(cfg, NewLogger("error"))
		for _, path := range []string{"/config", "/ice-config"} {
			response := httptest.NewRecorder()
			app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			record(name+" "+path, response)
		}
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/admin/config", nil)
		request.Header.Set("X-Admin-Password", cfg.AdminPassword)
		app.ServeHTTP(response, request)
		record(name+" /admin/config", response)
		app.Close()
	}

	// The admin save path also reports whether the change was persisted.
	saveApp := New(configs["default"], NewLogger("error"))
	saveResponse := httptest.NewRecorder()
	saveRequest := httptest.NewRequest(http.MethodPost, "/admin/config", strings.NewReader(`{"max_participants":3}`))
	saveRequest.Header.Set("X-Admin-Password", "admin-secret")
	saveApp.ServeHTTP(saveResponse, saveRequest)
	saveApp.Close()
	record("default POST /admin/config", saveResponse)

	// Credentials are derived from the clock, so the credentialed and
	// anonymous ICE payloads are produced directly with a fixed time.
	cfg := configs["turn_relay_creds"]
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for key, session := range map[string]string{
		"turn_relay_creds writeICEConfig credentials": "golden-reconnect-token",
		"turn_relay_creds writeICEConfig anonymous":   "",
	} {
		response := httptest.NewRecorder()
		writeICEConfig(response, cfg, browserICEServers(cfg, now, session))
		got[key] = goldenBody{response.Header().Get("Content-Type"), response.Body.String()}
	}

	if len(got) != len(want) {
		t.Fatalf("got %d responses, want %d", len(got), len(want))
	}
	for key, w := range want {
		g, ok := got[key]
		if !ok {
			t.Errorf("%s: missing response", key)
			continue
		}
		if g != w {
			t.Errorf("%s:\n got  %+v\n want %+v", key, g, w)
		}
	}
}
