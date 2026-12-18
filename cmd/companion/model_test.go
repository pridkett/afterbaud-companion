package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestModelCommand(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "" || !strings.Contains(string(body), "lantern") || strings.Contains(string(body), "SECRET") {
			t.Error("check must send only synthetic data")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"East."}}]}`)
	}))
	defer s.Close()
	t.Setenv("AFTERBAUD_MCP_URL", s.URL)
	t.Setenv("AFTERBAUD_MCP_TOKEN", "SECRET")
	t.Setenv("COMPANION_MODEL_KEY", "LEGACY_SECRET")
	t.Setenv("COMPANION_MODELS", "missing")
	path := filepath.Join(t.TempDir(), "models.json")
	config := `{"tasks":{"hints":"local"},"profiles":{"local":{"endpoint":"` + s.URL + `","model":"local-1","context_bytes":1024,"max_tokens":40,"call_budget":1,"timeout":"2s"}}}`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"model", "show", "-models", path}); err != nil || calls.Load() != 0 {
		t.Fatal("offline inspection failed", err)
	}
	if err := run(t.Context(), []string{"model", "check", "-models", path, "-task", "hints"}); err != nil || calls.Load() != 1 {
		t.Fatal("synthetic request failed", err)
	}
	if err := run(t.Context(), []string{"model", "check", "-models", path, "-task", "planning"}); err == nil || calls.Load() != 1 {
		t.Fatal("unexpected fallback")
	}
}
