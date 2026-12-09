package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configEnvKeys lists every variable LoadFromEnv reads. Clearing them keeps the
// override test independent of the developer's shell environment.
var configEnvKeys = []string{
	"ADMIN_PASSWORD", "APP_ENV", "APP_NAME", "CONFIG_FILE", "DEFAULT_AUDIO_BITRATE",
	"DEFAULT_CAMERA_QUALITY", "DEFAULT_SCREEN_BITRATE", "DEFAULT_SCREEN_FPS", "DEFAULT_VIDEO_BITRATE",
	"DEFAULT_VIDEO_CODEC", "DEFAULT_VIDEO_FPS", "DEFAULT_VIDEO_QUALITY", "ENABLE_SCREEN_SHARE",
	"HTTP_ADDR", "ICE_IPV4_ONLY", "ICE_PUBLIC_IP", "ICE_TRANSPORT_POLICY", "ICE_UDP_PORT_MAX",
	"ICE_UDP_PORT_MIN", "LOG_LEVEL", "MAX_AUDIO_BITRATE", "MAX_CAMERA_QUALITY", "MAX_PARTICIPANTS",
	"MAX_SCREEN_BITRATE", "MAX_SCREEN_FPS", "MAX_VIDEO_BITRATE",
	"MAX_VIDEO_FPS", "MAX_VIDEO_QUALITY", "MEETING_PASSWORD", "OPUS_DTX_ENABLED",
	"RECONNECT_TIMEOUT_SECONDS", "SIMULCAST_ENABLED", "STUN_SERVERS", "TRUSTED_PROXY_CIDRS",
	"TURN_CREDENTIAL_TTL_SECONDS", "TURN_PASSWORD", "TURN_SERVER_ALLOCATION_QUOTA", "TURN_SERVER_ENABLED", "TURN_SERVER_LISTEN_IP",
	"TURN_SERVER_PORT", "TURN_SERVER_REALM", "TURN_SERVER_RELAY_IP", "TURN_SERVER_RELAY_PORT_MAX",
	"TURN_SERVER_RELAY_PORT_MIN", "TURN_SERVER_TLS_CERT_FILE", "TURN_SERVER_TLS_KEY_FILE",
	"TURN_SERVER_TLS_PORT", "TURN_SHARED_SECRET", "TURN_TCP_ROTATE_SECONDS", "TURN_URL", "TURN_URLS",
	"TURN_USERNAME", "VIDEO_CODECS",
}

func TestLoadStoreLogsPersistedFieldsOverridingEnv(t *testing.T) {
	for _, key := range configEnvKeys {
		t.Setenv(key, "")
	}
	const secret = "admin-secret-value"
	tests := []struct {
		name      string
		persisted string
		want      string
	}{
		{name: "persisted file matches env", persisted: `{"max_participants": 5, "screen_share_enabled": true}`, want: ""},
		{name: "one field differs", persisted: `{"max_participants": 3, "screen_share_enabled": true}`,
			want: `"fields":["max_participants"]`},
		{name: "several fields differ", persisted: `{"max_participants": 3, "screen_share_enabled": false}`,
			want: `"fields":["max_participants","screen_share_enabled"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadFromEnv()
			if err != nil {
				t.Fatalf("LoadFromEnv() error = %v", err)
			}
			cfg.MaxParticipants = 5
			cfg.EnableScreenShare = true
			cfg.AdminPassword = secret
			cfg.ConfigFile = filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(cfg.ConfigFile, []byte(tt.persisted), 0600); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			if _, err := LoadStore(cfg, logger); err != nil {
				t.Fatalf("LoadStore() error = %v", err)
			}
			out := logs.String()
			if tt.want == "" {
				if strings.Contains(out, "persisted_settings_override_env") {
					t.Fatalf("unexpected override log: %s", out)
				}
				return
			}
			if !strings.Contains(out, "persisted_settings_override_env") || !strings.Contains(out, tt.want) {
				t.Fatalf("override log missing %s: %s", tt.want, out)
			}
			if strings.Contains(out, secret) {
				t.Fatalf("override log leaked a secret: %s", out)
			}
		})
	}
}
