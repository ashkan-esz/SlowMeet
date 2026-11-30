package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadStoreLogsPersistedFieldsOverridingEnv(t *testing.T) {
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
