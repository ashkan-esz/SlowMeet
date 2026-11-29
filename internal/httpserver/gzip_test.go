package httpserver

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// noRedirectClient fetches without transparent decoding so tests can inspect
// the exact bytes that crossed the wire.
func noRedirectClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// decodeSingleGzipMember decodes exactly one gzip member and fails if bytes
// follow it, which is what a stray trailing stream would look like.
func decodeSingleGzipMember(t *testing.T, body []byte) []byte {
	t.Helper()
	source := bytes.NewReader(body)
	reader, err := gzip.NewReader(source)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	reader.Multistream(false)
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("decode gzip: %v", err)
	}
	if source.Len() != 0 {
		t.Fatalf("%d trailing bytes after the gzip member", source.Len())
	}
	return decoded
}

// Fail-first: an uncompressed redirect with no body must not receive the
// empty gzip stream that withGzip's deferred Close writes.
func TestGzipUncompressedEmptyResponseHasNoBody(t *testing.T) {
	handler := New(testConfig(t), NewLogger("error"))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/admin", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusFound {
		t.Fatalf("POST /admin status = %d, want 302", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want none", got)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("body = %d bytes, want 0", recorder.Body.Len())
	}
}

// Fail-first: a 304 is bodyless, so nothing may be written after the status.
func TestGzipNotModifiedHasEmptyBody(t *testing.T) {
	handler := New(testConfig(t), NewLogger("error"))

	first := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	firstRequest.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(first, firstRequest)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("precompressed asset has no ETag")
	}

	revalidate := httptest.NewRecorder()
	revalidateRequest := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	revalidateRequest.Header.Set("Accept-Encoding", "gzip")
	revalidateRequest.Header.Set("If-None-Match", etag)
	handler.ServeHTTP(revalidate, revalidateRequest)

	if revalidate.Code != http.StatusNotModified {
		t.Fatalf("revalidation status = %d, want 304", revalidate.Code)
	}
	if revalidate.Body.Len() != 0 {
		t.Fatalf("304 body = %d bytes, want 0", revalidate.Body.Len())
	}
}

// Fail-first: the precompressed body must be exactly the advertised length and
// hold one gzip member with nothing trailing it.
func TestPrecompressedAssetBodyMatchesContentLength(t *testing.T) {
	handler := New(testConfig(t), NewLogger("error"))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	// ServeContent omits Content-Length when Content-Encoding is already set,
	// so the length is only checked when a handler advertised one.
	if got := recorder.Header().Get("Content-Length"); got != "" && got != strconv.Itoa(recorder.Body.Len()) {
		t.Fatalf("Content-Length = %q, body = %d bytes", got, recorder.Body.Len())
	}
	decodeSingleGzipMember(t, recorder.Body.Bytes())
}

// Fail-first: a non-compressible stream must pass through byte for byte, even
// when the handler flushes.
func TestWithGzipPassesNonCompressibleStreamUnchanged(t *testing.T) {
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if _, err := w.Write([]byte("abc")); err != nil {
			t.Errorf("Write: %v", err)
		}
		w.(http.Flusher).Flush()
	}))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/stream", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if got := recorder.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want none", got)
	}
	if got := recorder.Body.String(); got != "abc" {
		t.Fatalf("body = %q, want %q", got, "abc")
	}
}

// Pin: dynamic JSON is still compressed as one valid member.
func TestGzipCompressesDynamicJSON(t *testing.T) {
	handler := New(testConfig(t), NewLogger("error"))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/config", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if vary := recorder.Header().Get("Vary"); !strings.Contains(vary, "Accept-Encoding") {
		t.Fatalf("Vary = %q, want Accept-Encoding", vary)
	}
	decoded := decodeSingleGzipMember(t, recorder.Body.Bytes())
	if !json.Valid(decoded) {
		t.Fatalf("decoded body is not JSON: %q", decoded)
	}
}

// Pin: HEAD keeps the GET representation headers and sends no body.
func TestGzipHeadKeepsGetHeaders(t *testing.T) {
	server := httptest.NewServer(New(testConfig(t), NewLogger("error")))
	defer server.Close()

	request, err := http.NewRequest(http.MethodHead, server.URL+"/config", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Accept-Encoding", "gzip")
	response, err := noRedirectClient().Do(request)
	if err != nil {
		t.Fatalf("HEAD /config: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if got := response.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Fatalf("HEAD body = %d bytes, want 0", len(body))
	}
}

// Pin: a compressible response with no body still ends in a valid, empty gzip
// stream.
func TestWithGzipEmptyCompressibleBodyIsValidGzip(t *testing.T) {
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
	}))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/empty", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if got := recorder.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if decoded := decodeSingleGzipMember(t, recorder.Body.Bytes()); len(decoded) != 0 {
		t.Fatalf("decoded body = %q, want empty", decoded)
	}
}

// Fail-first: a 204 from a compressible handler stays bodyless; the deferred
// gzip Close must not write after it.
func TestWithGzipNoContentStaysEmpty(t *testing.T) {
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/none", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("204 body = %d bytes, want 0", recorder.Body.Len())
	}
}

// Fail-first (wire): a Flush before the first Write must not send the header
// block before the encoding decision, or the gzip body goes out unlabeled.
func TestWithGzipFlushBeforeWriteStillCompresses(t *testing.T) {
	server := httptest.NewServer(withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.(http.Flusher).Flush()
		if _, err := w.Write([]byte("hello")); err != nil {
			t.Errorf("Write: %v", err)
		}
	})))
	defer server.Close()

	request, err := http.NewRequest(http.MethodGet, server.URL+"/flush", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Accept-Encoding", "gzip")
	response, err := noRedirectClient().Do(request)
	if err != nil {
		t.Fatalf("GET /flush: %v", err)
	}
	defer response.Body.Close()

	if got := response.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if decoded := decodeSingleGzipMember(t, raw); string(decoded) != "hello" {
		t.Fatalf("decoded body = %q, want hello", decoded)
	}
}

// Benchmark: non-compressible pass-through cost under gzip negotiation.
func BenchmarkWithGzipPassThrough(b *testing.B) {
	payload := bytes.Repeat([]byte("x"), 1024)
	handler := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if _, err := w.Write(payload); err != nil {
			panic(errors.Join(errors.New("write payload"), err))
		}
	}))
	request := httptest.NewRequest(http.MethodGet, "/bin", nil)
	request.Header.Set("Accept-Encoding", "gzip")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
	}
}
