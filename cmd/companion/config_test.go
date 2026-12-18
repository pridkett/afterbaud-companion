package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/profile"
)

func TestConfiguredCommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, name := range []string{"COMPANION_CONFIG", "AFTERBAUD_MCP_URL", "AFTERBAUD_MCP_TOKEN", "COMPANION_MODEL", "COMPANION_MODEL_URL", "COMPANION_MODEL_KEY", "COMPANION_MODELS"} {
		t.Setenv(name, "")
	}
	command := func(args ...string) {
		t.Helper()
		if err := run(t.Context(), args); err != nil {
			t.Fatal(args, err)
		}
	}
	command("config", "init")
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	board := boardFixture(t, "home")
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer private-model" || strings.Contains(string(body), "first-key") || !strings.Contains(string(body), "small-model") {
			t.Error("model credentials or payload")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"East."}}]}`)
	}))
	defer model.Close()
	data := fmt.Sprintf(`[board]
url = %q
token = "first-key"
[model]
url = %q
name = "small-model"
key = "private-model"`, board.url, model.URL)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	command("config")
	command("scan")
	command("init", "-headless", "-games", "pit")
	dir, err := profile.Dir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "board-default.json"))
	if err != nil || !strings.Contains(string(raw), "config:board") || strings.Contains(string(raw), "first-key") || strings.Contains(string(raw), "private-model") {
		t.Fatal("expected only the board reference")
	}
	if err := os.WriteFile(path, []byte(strings.Replace(data, "first-key", "rotated-key", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	b, _, err := openBoard(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !b.UsesKey("rotated-key") {
		t.Fatal("ignored rotated file credential")
	}
	command("model", "show")
	if calls.Load() != 0 {
		t.Fatal("unexpected model request")
	}
	command("model", "check")
	if calls.Load() != 1 {
		t.Fatal("missing model check")
	}

	if err := os.WriteFile(path, []byte(strings.Replace(data, "private-model", "first-key", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"model", "check"}); err == nil || calls.Load() != 1 {
		t.Fatal("accepted board token for model")
	}
}

func TestConfiguredEndpointIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "settings.toml")
	t.Setenv("COMPANION_CONFIG", path)
	t.Setenv("COMPANION_MODEL_URL", "")
	t.Setenv("AFTERBAUD_MCP_URL", "")
	t.Setenv("COMPANION_MODEL_KEY", "rotated-model")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "rotated-board")
	const settings = `[model]
url = "https://first.example/api"
[board]
url = "https://first.example/mcp"
`
	if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusBadRequest) }))
	defer other.Close()
	if key, err := profile.EndpointSecret(t.Context(), config.BoardRef, other.URL); err == nil || key != "" {
		t.Fatal("saved board received another endpoint's token")
	}
	route := filepath.Join(home, "routes.json")
	data := fmt.Sprintf(`{"profiles":{"other":{"api":"responses","endpoint":%q,"model":"fixture","key_ref":"config:model","timeout":"2s","context_bytes":4096,"max_tokens":100,"call_budget":1}},"tasks":{"hints":"other"}}`, other.URL)
	if err := os.WriteFile(route, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(t.Context(), []string{"model", "check", "-models", route})
	if err == nil || !strings.Contains(err.Error(), "URL") || calls.Load() != 0 {
		t.Fatal("expected URL refusal before network access", err, calls.Load())
	}
	t.Setenv("EXPLICIT_TEST_KEY", "chosen")
	if key, err := profile.EndpointSecret(t.Context(), "env:EXPLICIT_TEST_KEY", other.URL); err != nil || key != "chosen" {
		t.Fatal("explicit reference", err)
	}
}
