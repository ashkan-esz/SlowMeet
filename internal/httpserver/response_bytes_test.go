package httpserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// The health probes and /metrics are read by external monitors that compare
// bytes, so their exact output is pinned here, not only their semantics.
func TestHealthAndReadyBodiesAreExact(t *testing.T) {
	app := New(testConfig(t), NewLogger("error"))
	defer app.Close()

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/health", "{\"status\":\"ok\"}\n"},
		{"/ready", "{\"status\":\"ready\"}\n"},
	} {
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", tc.path, response.Code)
		}
		if got := response.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("%s Content-Type = %q, want application/json", tc.path, got)
		}
		if got := response.Body.String(); got != tc.body {
			t.Fatalf("%s body = %q, want %q", tc.path, got, tc.body)
		}
	}
}

func TestMetricsBodyIsExact(t *testing.T) {
	app := New(testConfig(t), NewLogger("error"))
	defer app.Close()
	app.SetTURNStats(func() TURNStats {
		return TURNStats{
			Allocations: 7, TCPConnections: 3, TLSConnections: 1, QuotaRejections: 2,
			AuthFailuresNoExpiry: 3, AuthFailuresExpired: 4, AuthFailuresIntegrity: 5, PeerDenied: 6,
		}
	})

	response := httptest.NewRecorder()
	app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", response.Code)
	}
	if got := response.Header().Get("Content-Type"); got != "text/plain; version=0.0.4" {
		t.Fatalf("metrics Content-Type = %q, want text/plain; version=0.0.4", got)
	}
	want, err := os.ReadFile("testdata/metrics_idle_relay.golden")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if got := response.Body.String(); got != string(want) {
		t.Fatalf("metrics body changed.\n got:\n%s\nwant:\n%s", got, want)
	}
}
