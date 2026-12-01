package httpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Concurrent admin saves must each update, apply and broadcast as one unit.
// The final persisted value must be the one every later reader sees, and it
// must be one of the values that was saved.
func TestConcurrentAdminSavesLeaveStoreAndAppliedValueConsistent(t *testing.T) {
	cfg := testConfig(t)
	handler := New(cfg, NewLogger("error"))

	const saves = 8
	var wg sync.WaitGroup
	for i := 0; i < saves; i++ {
		wg.Add(1)
		go func(max int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"max_participants":%d}`, max)
			request := httptest.NewRequest(http.MethodPost, "/admin/config", bytes.NewBufferString(body))
			request.Header.Set("X-Admin-Password", "admin-secret")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Errorf("admin save max=%d status = %d, body = %s", max, response.Code, response.Body.String())
			}
		}(3 + i)
	}
	wg.Wait()

	request := httptest.NewRequest(http.MethodGet, "/admin/config", nil)
	request.Header.Set("X-Admin-Password", "admin-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin read status = %d, body = %s", response.Code, response.Body.String())
	}
	var public struct {
		MaxParticipants int `json:"max_participants"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &public); err != nil {
		t.Fatalf("admin read body is not JSON: %v", err)
	}
	if public.MaxParticipants < 3 || public.MaxParticipants >= 3+saves {
		t.Fatalf("final max_participants = %d, want one of the saved values 3..%d", public.MaxParticipants, 2+saves)
	}
}
