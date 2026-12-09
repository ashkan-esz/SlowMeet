package httpserver

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestICEPortRangeWarning(t *testing.T) {
	tests := []struct {
		name            string
		startRoom       int
		savedRoom       string
		wantAtStartup   bool
		wantAfterSaving bool
	}{
		{"fits", 5, `{"max_participants":10}`, false, false},
		{"admin raises the room past the range", 5, `{"max_participants":100}`, false, true},
		{"too small at startup", 100, `{"max_participants":5}`, true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := testConfig(t)
			cfg.ICEUDPPortMin, cfg.ICEUDPPortMax = 50000, 50100
			cfg.MaxParticipants = test.startRoom
			var output bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelWarn}))
			handler := New(cfg, logger)
			if got := strings.Contains(output.String(), "ice_udp_port_range_small"); got != test.wantAtStartup {
				t.Fatalf("warned at startup = %t, want %t: %s", got, test.wantAtStartup, output.String())
			}

			output.Reset()
			request := httptest.NewRequest(http.MethodPost, "/admin/config", strings.NewReader(test.savedRoom))
			request.Header.Set("X-Admin-Password", "admin-secret")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("admin save status = %d, body = %s", response.Code, response.Body.String())
			}
			if got := strings.Contains(output.String(), "ice_udp_port_range_small"); got != test.wantAfterSaving {
				t.Fatalf("warned after saving = %t, want %t: %s", got, test.wantAfterSaving, output.String())
			}
		})
	}
}
