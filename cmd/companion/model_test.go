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

func TestModelCompare(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		reply := []string{"Two tiles east.", "0", "Finished in 2 turns with 1 action."}[n-1]
		io.WriteString(w, `{"choices":[{"message":{"content":"`+reply+`"}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`)
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "models.json")
	data := `{"tasks":{"hints":"p","planning":"p","summaries":"p"},"profiles":{"p":{"endpoint":"` + s.URL + `","model":"local","timeout":"5s","call_budget":3,"context_bytes":4096,"max_tokens":100,"usd_per_million":{"input":2,"output":3}}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANION_MODELS", path)
	t.Setenv("COMPANION_MODEL_KEY", "private-marker")
	offline := render(t, []string{"model", "compare"}, false, 80)
	if strings.Count(offline, "fixture tokens") != 9 || strings.Count(offline, "expected answer match") != 9 || strings.Contains(offline, "private-marker") || calls.Load() != 0 {
		t.Fatal(offline)
	}
	for _, args := range [][]string{{"model", "compare", "-live"}, {"model", "compare", "-models", path}} {
		if run(t.Context(), args) == nil || calls.Load() != 0 {
			t.Fatal("incomplete opt-in allowed")
		}
	}
	live := render(t, []string{"model", "compare", "-live", "-models", path}, false, 80)
	if strings.Count(live, "reported tokens in/out 100/10  estimated cost $0.00023000  expected answer match") != 3 || calls.Load() != 3 {
		t.Fatal(live)
	}
}
