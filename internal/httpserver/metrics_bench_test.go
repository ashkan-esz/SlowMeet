package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// BenchmarkMetricsScrape measures one /metrics scrape, the per-request
// allocation cost a monitor pays every interval.
func BenchmarkMetricsScrape(b *testing.B) {
	app := New(testConfig(b), NewLogger("error"))
	defer app.Close()
	app.SetTURNStats(func() TURNStats {
		return TURNStats{Allocations: 7, TCPConnections: 3, TLSConnections: 1}
	})
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response := httptest.NewRecorder()
		app.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			b.Fatalf("metrics status = %d, want 200", response.Code)
		}
	}
}
