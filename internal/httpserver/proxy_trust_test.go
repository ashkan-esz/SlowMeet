package httpserver

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A request that came through a local proxy TRUSTED_PROXY_CIDRS does not name
// is logged once, without its forwarded header, and flagged on /metrics.
func TestUntrustedLocalProxyIsReportedOnce(t *testing.T) {
	for _, test := range []struct {
		name    string
		trusted []string
		want    string
	}{
		{"nothing trusted", nil, "slowmeet_trusted_proxy_misconfigured 1\n"},
		{"loopback trusted", []string{"127.0.0.1/32", "::1/128"}, "slowmeet_trusted_proxy_misconfigured 0\n"},
	} {
		cfg := testConfig(t)
		cfg.TrustedProxyCIDRs = test.trusted
		var logs bytes.Buffer
		app := New(cfg, slog.New(slog.NewJSONHandler(&logs, nil)))
		for range 3 {
			request := httptest.NewRequest(http.MethodGet, "/health", nil)
			request.RemoteAddr = "127.0.0.1:41000"
			request.Header.Set("X-Forwarded-For", "198.51.100.77")
			app.ServeHTTP(httptest.NewRecorder(), request)
		}
		metrics := httptest.NewRecorder()
		app.ServeHTTP(metrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if !strings.Contains(metrics.Body.String(), test.want) {
			t.Errorf("%s: /metrics lacks %q", test.name, strings.TrimSpace(test.want))
		}
		warnings := strings.Count(logs.String(), "trusted_proxy_not_configured")
		if wantWarnings := map[bool]int{true: 0, false: 1}[test.trusted != nil]; warnings != wantWarnings {
			t.Errorf("%s: logged the warning %d times, want %d", test.name, warnings, wantWarnings)
		}
		if strings.Contains(logs.String(), "198.51.100.77") {
			t.Errorf("%s: the forwarded client address was logged", test.name)
		}
	}
}
