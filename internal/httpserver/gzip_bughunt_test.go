package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A response that withGzip compresses is a different representation from the
// identity bytes its handler tagged with a strong ETag, so the ETag must be
// weakened when the gzip coding is applied.
func TestWithGzipWeakensStrongETagOnCompressedResponse(t *testing.T) {
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("ETag", `"identity-hash"`)
		_, _ = w.Write([]byte("hello hello hello hello hello hello"))
	}))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/asset.txt", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if recorder.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", recorder.Header().Get("Content-Encoding"))
	}
	if got := recorder.Header().Get("ETag"); !strings.HasPrefix(got, "W/") {
		t.Fatalf("ETag on gzip response = %q, want a weak ETag (W/ prefix)", got)
	}
}
