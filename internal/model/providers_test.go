package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNativeBoundaries(t *testing.T) {
	t.Setenv("AFTERBAUD_MCP_TOKEN", "BOARD_KEY")
	t.Setenv("COMPANION_MODEL_KEY_A", "MESSAGE_KEY")
	t.Setenv("COMPANION_MODEL_KEY_B", "RESPONSE_KEY")
	t.Setenv("COMPANION_MODEL_KEY", "LEGACY_KEY")
	// Exercise each native API on each task. A provider must see exactly
	// its own credential and the projection for this request.
	for _, api := range []string{"messages", "responses"} {
		for _, task := range []Task{Hints, Planning, Summaries} {
			t.Run(api+"/"+string(task), func(t *testing.T) {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					data, _ := io.ReadAll(req.Body)
					var body struct {
						Model, Input, System, Instructions string
						Messages                           []message
						Store                              *bool
						Max                                int `json:"max_tokens"`
						MaxOut                             int `json:"max_output_tokens"`
						Tools                              []struct {
							Name, Type string
							Schema     json.RawMessage `json:"input_schema"`
							Parameters json.RawMessage
							Strict     bool
						}
						Choice struct{ Name, Type string } `json:"tool_choice"`
					}
					if json.Unmarshal(data, &body) != nil || body.Model != "small" || req.Method != "POST" || strings.Contains(string(data), "_KEY") || strings.Contains(string(data), "previous_response") {
						t.Error("invalid request or leaked secret/history")
					}
					in := body.Input
					if api == "messages" {
						if req.Header.Get("Authorization") != "" || req.Header.Get("x-api-key") != "MESSAGE_KEY" || req.Header.Get("anthropic-version") != "2023-06-01" || body.System == "" || body.Max != 70 || len(body.Messages) != 1 || body.Messages[0].Role != "user" || body.Input != "" {
							t.Error("invalid Messages envelope")
							return
						}
						in = body.Messages[0].Content
					} else if req.Header.Get("Authorization") != "Bearer RESPONSE_KEY" || req.Header.Get("x-api-key") != "" || req.Header.Get("anthropic-version") != "" || body.Store == nil || *body.Store || body.MaxOut != 70 || body.Instructions == "" || len(body.Messages) != 0 {
						t.Error("invalid Responses envelope")
					}
					for kind, marker := range map[Task]string{Hints: "lantern", Planning: "sprint", Summaries: "finished"} {
						if strings.Contains(in, marker) != (task == kind) {
							t.Error("wrong projection")
						}
					}
					if task == Planning {
						if !strings.Contains(body.System+body.Instructions, "Play in character") || !strings.Contains(body.System+body.Instructions, "Call choose_option") {
							t.Error("missing roleplaying or tool instructions")
						}
						if len(body.Tools) != 1 || body.Tools[0].Name != choiceName || body.Choice.Name != choiceName {
							t.Error("wrong planning tool")
							return
						}
						tool := body.Tools[0]
						if api == "messages" && (body.Choice.Type != "tool" || string(tool.Schema) != choiceSchema) || api == "responses" && (body.Choice.Type != "function" || tool.Type != "function" || string(tool.Parameters) != choiceSchema || !tool.Strict) {
							t.Error("wrong schema or tool choice")
						}
					} else if len(body.Tools) != 0 {
						t.Error("unexpected tools")
					}
					io.WriteString(w, string(fixtures[api][task]))
				}))
				defer s.Close()
				p := fixture(s.URL)
				p.API = api
				p.KeyRef = map[string]string{"messages": "env:COMPANION_MODEL_KEY_A", "responses": "env:COMPANION_MODEL_KEY_B"}[api]
				m, err := router(t, p).Measure(t.Context(), task)
				if err != nil || !m.Matched || m.Usage.Input == nil || m.Usage.Output == nil || m.EstimatedUSD != nil {
					t.Fatal(m, err)
				}
			})
		}
	}
}

func TestProviderFailureModes(t *testing.T) {
	for _, api := range []string{"chat", "messages", "responses"} {
		t.Run(api, func(t *testing.T) {
			var attempts atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				attempts.Add(1)
				http.Error(w, "sensitive details", 429)
			}))
			defer s.Close()
			p := fixture(s.URL)
			p.API = api
			r := router(t, p)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if !errors.Is(r.Check(ctx, Hints), context.Canceled) || r.Remaining(Hints) != 2 {
				t.Fatal("canceled request charged")
			}
			p.ContextBytes = 1
			if router(t, p).Check(t.Context(), Planning) == nil || attempts.Load() != 0 {
				t.Fatal("context limit ignored")
			}
			if err := r.Check(t.Context(), Hints); !errors.Is(err, ErrRateLimit) || r.Remaining(Hints) != 1 || attempts.Load() != 1 {
				t.Fatal("rate limit ignored or retried", err)
			}
			for task, reply := range fixtures[api] {
				r := router(t, Profile{API: api, Endpoint: s.URL, Model: "fixture", Timeout: "5s", CallBudget: 2, MaxTokens: 1, ContextBytes: 4096})
				r.transport = reply[:len(reply)-1]
				if !errors.Is(r.Check(t.Context(), task), ErrReply) {
					t.Fatal("accepted truncated JSON")
				}
				r.transport = reply
				if !(task == Planning && api == "chat") && !errors.Is(r.Check(t.Context(), task), ErrReply) {
					t.Fatal("ignored output cap")
				}
			}
		})
	}
}

func TestRejectPartialRepliesAndUnsafeProposals(t *testing.T) {
	for _, tc := range []struct {
		api  string
		task Task
		body string
	}{
		{"chat", Hints, `{"choices":[{"finish_reason":null,"message":{"content":"cut"}}]}`},
		{"chat", Planning, `{"choices":[{"message":{"content":"0","tool_calls":[{"name":"reset"}]}}]}`},
		{"messages", Hints, `{"type":"message","role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"cut"}]}`},
		{"messages", Planning, `{"type":"message","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"choose_option","input":{"index":0}},{"type":"text","text":"yes"}]}`},
		{"messages", Planning, `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"0"}]}`},
		{"responses", Hints, `{"status":"incomplete","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"cut"}]}]}`},
		{"responses", Planning, `{"status":"completed","output":[{"type":"function_call","status":"in_progress","name":"choose_option","arguments":"{\"index\":0}"}]}`},
		{"responses", Planning, `{"status":"completed","output":[{"type":"function_call","status":"completed","name":"choose_option","arguments":"{\"index\":0}"},{"type":"web_search_call"}]}`},
		{"responses", Planning, `{"status":"completed","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"0"}]}]}`},
	} {
		p := fixture("https://fixture.invalid")
		p.API = tc.api
		r := router(t, p)
		r.transport = replay(tc.body)
		if !errors.Is(r.Check(t.Context(), tc.task), ErrReply) {
			t.Errorf("accepted %s %s", tc.api, tc.body)
		}
	}
	for _, api := range []string{"messages", "responses"} {
		p := fixture("https://fixture.invalid")
		p.API = api
		good := string(fixtures[api][Planning])
		for _, args := range []string{`{"index":null}`, `{"index":"0"}`, `{"index":0.1}`, `{"index":0,"index":1}`, `{"index":0,"extra":0}`, `{"index":2}`, `{"INDEX":0}`, `{}`} {
			old := `{"index":0}`
			if api == "responses" {
				old = strings.ReplaceAll(old, `"`, `\"`)
				args = strings.ReplaceAll(args, `"`, `\"`)
			}
			r := router(t, p)
			r.transport = replay(strings.Replace(good, old, args, 1))
			if r.Check(t.Context(), Planning) == nil {
				t.Errorf("%s accepted %s", api, args)
			}
			r.transport = replay(strings.Replace(good, choiceName, "reset", 1))
			if !errors.Is(r.Check(t.Context(), Planning), ErrReply) {
				t.Fatal("unknown tool accepted")
			}
		}
	}
}

func TestNativeConfiguration(t *testing.T) {
	for _, tc := range []struct{ api, url string }{
		{"invalid", "https://fixture.invalid"},
		{"messages", "https://api.anthropic.com/v1/messages"},
		{"responses", "https://api.openai.com/v1/responses"},
	} {
		p := fixture(tc.url)
		p.API = tc.api
		if _, err := New(Config{Profiles: map[string]Profile{"p": p}, Tasks: map[Task]string{Hints: "p"}}); err == nil {
			t.Fatal("accepted unknown adapter or missing native credential")
		}
	}
}

func TestIgnoreOnlyLeadingReasoning(t *testing.T) {
	for _, tc := range []struct{ api, field, metadata string }{
		{"responses", `"output":[`, `{"type":"reasoning","summary":[{"type":"summary_text","text":"secret"}]},`},
		{"messages", `"content":[`, `{"type":"thinking","thinking":"secret"},{"type":"redacted_thinking","data":"hidden"},`},
	} {
		p := fixture("https://fixture.invalid")
		p.API = tc.api
		r := router(t, p)
		r.transport = replay(strings.Replace(string(fixtures[tc.api][Hints]), tc.field, tc.field+tc.metadata, 1))
		text, err := r.Hint(t.Context(), Scene{Question: "where?", Panel: "world"})
		if err != nil || text != "Two steps east." {
			t.Fatal("unexpected hint or reasoning leak")
		}
		r.transport = replay(strings.Replace(string(fixtures[tc.api][Planning]), tc.field, tc.field+tc.metadata, 1))
		if err := r.Check(t.Context(), Planning); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeSwitchIsolation(t *testing.T) {
	t.Setenv("COMPANION_MODEL_KEY_A", "MESSAGE_KEY")
	t.Setenv("COMPANION_MODEL_KEY_B", "RESPONSE_KEY")
	endpoint := func(api, question, private string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			data, _ := io.ReadAll(req.Body)
			if !strings.Contains(string(data), question) || strings.Contains(string(data), private) || strings.Contains(string(data), "old answer") || strings.Contains(string(data), "_KEY") {
				t.Error("leak across requests")
			}
			if api == "messages" && (req.Header.Get("x-api-key") != "MESSAGE_KEY" || req.Header.Get("Authorization") != "") || api == "responses" && (req.Header.Get("Authorization") != "Bearer RESPONSE_KEY" || req.Header.Get("x-api-key") != "") {
				t.Error("leak across credentials")
			}
			io.WriteString(w, strings.Replace(string(fixtures[api][Hints]), "Two steps east.", "old answer", 1))
		}))
		t.Cleanup(s.Close)
		return s
	}
	a := fixture(endpoint("messages", "first prompt", "second prompt").URL)
	a.API, a.KeyRef = "messages", "env:COMPANION_MODEL_KEY_A"
	b := fixture(endpoint("responses", "second prompt", "first prompt").URL)
	b.API, b.KeyRef = "responses", "env:COMPANION_MODEL_KEY_B"
	r, err := New(Config{Profiles: map[string]Profile{"a": a, "b": b}, Tasks: map[Task]string{Hints: "a"}})
	if err != nil {
		t.Fatal(err)
	}
	r = r.WithBoardKey(func(string) bool { return false })
	for i, q := range []string{"first prompt", "second prompt"} {
		if i == 1 && !r.SelectHints("b") {
			t.Fatal("switch unavailable")
		}
		if _, err := r.Hint(t.Context(), Scene{Question: q, Panel: "world"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderErrorPrivacy(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "echoed player input", http.StatusBadRequest)
	}))
	defer s.Close()
	r := router(t, fixture(s.URL))
	_, err := r.Hint(t.Context(), Scene{Question: "where?", Panel: "world"})
	if err == nil || strings.Contains(err.Error(), "echoed player input") {
		t.Fatal("live errors must not echo provider content")
	}
	if err := r.Check(t.Context(), Hints); err == nil || !strings.Contains(err.Error(), "echoed player input") {
		t.Fatal("missing synthetic diagnostic", err)
	}
}
