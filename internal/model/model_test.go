package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(endpoint string) Profile {
	return Profile{Endpoint: endpoint, Model: "small", Timeout: "3s", ContextBytes: 4096, MaxTokens: 70, CallBudget: 2}
}

func router(t *testing.T, p Profile) *Router {
	t.Helper()
	r, err := New(Config{Profiles: map[string]Profile{"local": p}, Tasks: map[Task]string{Hints: "local", Planning: "local", Summaries: "local"}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTaskRouting(t *testing.T) {
	t.Setenv("AFTERBAUD_MCP_TOKEN", "BOARD_KEY")
	t.Setenv("COMPANION_MODEL_KEY", "LEGACY_KEY")
	t.Setenv("COMPANION_MODEL_KEY_REMOTE", "REMOTE_KEY")
	var local, remote atomic.Int32
	provider := func(calls *atomic.Int32, model, key string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			data, _ := io.ReadAll(r.Body)
			var request struct {
				Model     string
				MaxTokens int `json:"max_tokens"`
				Messages  []message
			}
			if r.Method != "POST" || r.Header.Get("Authorization") != key || strings.Contains(string(data), "_KEY") || json.Unmarshal(data, &request) != nil || request.Model != model || request.MaxTokens != 70 || len(request.Messages) != 2 {
				t.Error("wrong endpoint, model, credential or request")
				return
			}
			input := request.Messages[1].Content
			answer := "done"
			if model == "big" {
				if !strings.Contains(input, "options") || strings.Contains(input, "lantern") {
					t.Error("unexpected planning context")
				}
				answer = "0"
			} else if !strings.Contains(input, "lantern") && !strings.Contains(input, "finished") {
				t.Error("unexpected local context")
			}
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`+answer+`"},"finish_reason":"stop"}]}`)
		}))
	}
	first := provider(&local, "small", "")
	defer first.Close()
	second := provider(&remote, "big", "Bearer REMOTE_KEY")
	defer second.Close()
	hosted := fixture(second.URL)
	hosted.Model = "big"
	hosted.KeyRef = "env:COMPANION_MODEL_KEY_REMOTE"
	cfg := Config{
		Profiles: map[string]Profile{"one": fixture(first.URL), "two": hosted},
		Tasks:    map[Task]string{Hints: "one", Planning: "two", Summaries: "one"},
	}
	data, _ := json.Marshal(cfg)
	path := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANION_MODELS", path)
	r, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	info, err := r.Describe(Planning)
	if err != nil || !strings.Contains(info, second.URL) || !strings.Contains(info, "numeric stats") || strings.Contains(info, "_KEY") || local.Load()+remote.Load() != 0 {
		t.Fatal("unsafe or incomplete offline route description")
	}
	for _, task := range []Task{Hints, Planning, Summaries} {
		if err := r.Check(t.Context(), task); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Check(t.Context(), Hints); !errors.Is(err, ErrBudget) || local.Load() != 2 || remote.Load() != 1 || r.Remaining(Planning) != 1 {
		t.Fatal("routing or shared budget failure")
	}
}

func TestNoFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COMPANION_CONFIG", "")
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer other.Close()
	t.Setenv("COMPANION_MODEL_URL", other.URL)
	t.Setenv("COMPANION_MODEL", "legacy")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_KEY", "")
	r, err := Load("")
	if err != nil || r.Remaining(Hints) != -1 || r.routes[Planning] != r.routes[Hints] || r.routes[Summaries] != nil {
		t.Fatal("wrong legacy routes")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("fell back after config error")
	}
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	r, err = New(Config{Profiles: map[string]Profile{"one": fixture(first.URL), "two": fixture(other.URL)}, Tasks: map[Task]string{Hints: "one", Planning: "two"}})
	if err != nil || r.Check(t.Context(), Hints) == nil || calls.Load() != 0 || r.Remaining(Hints) != 1 {
		t.Fatal("redirect, fallback or uncharged attempt")
	}
}

func TestPreflight(t *testing.T) {
	t.Setenv("AFTERBAUD_MCP_TOKEN", "BOARD_KEY")
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer s.Close()
	for _, ref := range []string{"env:AFTERBAUD_MCP_TOKEN", "keychain:board", "secret"} {
		p := fixture(s.URL)
		p.KeyRef = ref
		if _, err := New(Config{Profiles: map[string]Profile{"p": p}, Tasks: map[Task]string{Hints: "p"}}); err == nil {
			t.Fatal("accepted invalid credential")
		}
	}
	p := fixture(s.URL)
	p.KeyRef = "env:COMPANION_MODEL_KEY"
	r := router(t, p).WithBoardKey(func(k string) bool { return k == "CUSTOM_BOARD_KEY" })
	for _, value := range []string{"", "BOARD_KEY", "CUSTOM_BOARD_KEY"} {
		t.Setenv("COMPANION_MODEL_KEY", value)
		if r.Check(t.Context(), Hints) == nil || r.Remaining(Hints) != 2 {
			t.Fatal("missing or repeated key sent")
		}
	}
	p.KeyRef = ""
	p.ContextBytes = 1
	r = router(t, p)
	if r.Check(t.Context(), Hints) == nil || r.Remaining(Hints) != 2 || calls.Load() != 0 {
		t.Fatal("oversized context or unsafe preflight")
	}
}

func TestUntrustedResponses(t *testing.T) {
	for _, bad := range []string{
		`{}`, `{"choices":[{"message":{"content":"ok"}}]}{}`, `{"choices":[{"message":{"content":"/reset"}}]}`,
		`{"choices":[{"message":{"content":"text\u001b"}}]}`, `{"choices":[{"message":{"content":"ok","tool_calls":[{}]}}]}`,
		`{"choices":[{"finish_reason":"length","message":{"content":"cut"}}]}`,
		`{"choices":[{"message":{"content":"text"}}],"usage":{"completion_tokens":71}}`,
		`{"choices":[{"message":{"content":"ok"}}]}` + strings.Repeat(" ", 1<<20),
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, bad) }))
		r := router(t, fixture(s.URL))
		err := r.Check(t.Context(), Hints)
		s.Close()
		if err == nil || r.Remaining(Hints) != 1 {
			t.Fatal("accepted invalid response or uncharged request")
		}
	}
}

func TestPlan(t *testing.T) {
	for _, content := range []string{"1", "2", "-1", "0;delete", "reset"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"choices":[{"message":{"content":"`+content+`"}}]}`)
		}))
		r := router(t, fixture(s.URL))
		got, err := r.Plan(t.Context(), Turn{Game: "sample", Goal: "Rest", Options: []string{"look", "wait"}})
		s.Close()
		if content == "1" {
			if got != "wait" || err != nil {
				t.Fatal(got, err)
			}
		} else if got != "" || err == nil {
			t.Fatal("accepted unoffered action")
		}
	}
}

func TestTimeout(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { time.Sleep(100 * time.Millisecond) }))
	defer s.Close()
	p := fixture(s.URL)
	p.Timeout = "20ms"
	r := router(t, p)
	if err := r.Check(t.Context(), Hints); !errors.Is(err, context.DeadlineExceeded) || r.Remaining(Hints) != 1 {
		t.Fatal(err)
	}
}

func TestConcurrentBudget(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer s.Close()
	r := router(t, fixture(s.URL))
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if err := r.Check(t.Context(), Hints); err != nil && !errors.Is(err, ErrBudget) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatal("concurrent overspend")
	}
}

func TestConsider(t *testing.T) {
	for _, reply := range []string{"YES", "yes", "YES trade", "NO", "walk"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			body, _ := io.ReadAll(req.Body)
			if !strings.Contains(string(body), "coin") {
				t.Error("missing target")
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"`+reply+`"}}]}`)
		}))
		r := router(t, fixture(s.URL))
		if r.Consider(t.Context(), "pickup", Object{Name: "coin"}) != (reply == "YES") {
			t.Fatal("unexpected proposal decision")
		}
		s.Close()
	}
}

func TestHintsSelection(t *testing.T) {
	cfg := Config{Profiles: map[string]Profile{"local": fixture("http://localhost"), "other": fixture("https://provider.invalid/private")}, Tasks: map[Task]string{Hints: "local", Planning: "local"}}
	r, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.routes[Hints].reserve()
	if r.SelectHints("unknown") || !r.SelectHints("other") || r.Remaining(Hints) != 2 || r.Remaining(Planning) != 1 {
		t.Fatal("incorrect switch")
	}
	r.routes[Hints].reserve()
	r.routes[Hints].reserve()
	if !r.SelectHints("local") || r.Remaining(Hints) != 1 || r.SelectHints("other") {
		t.Fatal("switch reset budgets")
	}
}

func TestDefaultHintsHaveNoCallLimit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_URL", "http://localhost:1234")
	t.Setenv("COMPANION_MODEL", "fixture")
	r, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := r.routes[Hints].reserve(); err != nil {
			t.Fatal(err)
		}
	}
	if r.Remaining(Hints) != -1 {
		t.Fatal("default hints capped")
	}
}
