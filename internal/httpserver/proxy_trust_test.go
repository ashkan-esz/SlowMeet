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

func TestBuildInfoReportsACleanRevision(t *testing.T) {
	for _, test := range []struct{ revision, want string }{
		{"", ""},
		{"7282399abc", `slowmeet_build_info{revision="7282399abc"} 1` + "\n"},
		{`bad"}\n x`, `slowmeet_build_info{revision="badnx"} 1` + "\n"},
	} {
		app := New(testConfig(t), NewLogger("error"))
		app.SetRevision(test.revision)
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		body := response.Body.String()
		if test.want == "" {
			if strings.Contains(body, "slowmeet_build_info") {
				t.Errorf("revision %q: build info shown without a revision", test.revision)
			}
			continue
		}
		if !strings.HasPrefix(body, test.want) {
			t.Errorf("revision %q: /metrics starts %q, want %q", test.revision, body[:min(len(body), 60)], test.want)
		}
	}
}
