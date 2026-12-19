package cli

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

func TestModelCheckDiagnostics(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL", "test-model")
	t.Setenv("COMPANION_MODEL_KEY", "private-key")
	for _, tc := range []struct {
		api, path, field, body, want string
		status                       int
	}{
		{"chat", "/v1/chat/completions", "messages", `{"error":{"code":"unknown_model","message":"Model unavailable for private-key\n\u001b[31m"}}`, "HTTP 404 Not Found — Model unavailable for [redacted]", 404},
		{"responses", "/v1/responses", "input", `{"error":{"message":"Invalid input","type":"invalid_request_error"}}`, "HTTP 400 Bad Request — Invalid input (invalid_request_error)", 400},
		{"messages", "/v1/messages", "messages", `{"type":"error","error":{"type":"authentication_error","message":"Bad key"}}`, "HTTP 401 Unauthorized — Bad key (authentication_error)", 401},
		{"responses", "/v1/responses", "input", "Too many requests", "HTTP 429 Too Many Requests — Too many requests", 429},
		{"chat", "/v1/chat/completions", "messages", `{"error":{"message":"Unknown deployment"}}`, "Unknown deployment", 200},
	} {
		t.Run(tc.api+tc.path, func(t *testing.T) {
			var calls atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.URL.Path != tc.path || !strings.Contains(string(body), `"`+tc.field+`":`) {
					t.Errorf("wrong request to %s", r.URL.Path)
				}
				if tc.api == "messages" {
					if r.Header.Get("x-api-key") != "private-key" || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "" {
						t.Error("wrong Messages authentication")
					}
				} else if r.Header.Get("Authorization") != "Bearer private-key" {
					t.Error("wrong bearer credential")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			t.Setenv("COMPANION_MODEL_URL", s.URL+"/v1/")
			t.Setenv("COMPANION_MODEL_API", tc.api)
			var buf strings.Builder
			out := display{Writer: &buf, width: 80}
			args := []string{"model", "check"}
			err := dispatch(t.Context(), args, out)
			if err == nil || calls.Load() != 1 {
				t.Fatal("expected exactly one failed request")
			}
			diagnostic(out, args, err)
			got := buf.String()
			if !strings.Contains(got, "POST "+s.URL+tc.path) || !strings.Contains(got, tc.want) || strings.Count(got, "\n") != 2 {
				t.Fatal(got)
			}
			for _, unwanted := range []string{"private-key", "\033", "expected answer", "legacy", "calls left", "tokens", "Try companion"} {
				if strings.Contains(got, unwanted) {
					t.Errorf("unexpected %q in check output", unwanted)
				}
			}
		})
	}
}

func TestCheckNextStep(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":"Two steps east."}}]}`)
	}))
	defer server.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_API", "chat")
	t.Setenv("COMPANION_MODEL_KEY", "")
	t.Setenv("COMPANION_MODEL", "example")
	t.Setenv("COMPANION_MODEL_URL", server.URL)
	if got := render(t, []string{"model", "check"}, false, 80); !strings.Contains(got, "automatically") || strings.Contains(got, "press Enter") || !strings.Contains(got, companionCommand()) {
		t.Fatal("missing next step", got)
	}
}
