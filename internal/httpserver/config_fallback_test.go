package httpserver

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestUnreadableConfigFileIsNotOverwrittenByAdminSave(t *testing.T) {
	cfg := testConfig(t)
	broken := []byte(`{"max_participants": `)
	if err := os.WriteFile(cfg.ConfigFile, broken, 0600); err != nil {
		t.Fatal(err)
	}
	handler := New(cfg, NewLogger("error"))

	request := httptest.NewRequest(http.MethodPost, "/admin/config", bytes.NewBufferString(`{"max_participants":3}`))
	request.Header.Set("X-Admin-Password", "admin-secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin save status = %d, body = %s", response.Code, response.Body.String())
	}

	data, err := os.ReadFile(cfg.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, broken) {
		t.Fatalf("unreadable config file was overwritten: %q", data)
	}
}
