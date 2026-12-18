package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHintInvestigation(t *testing.T) {
	for _, api := range []string{"chat", "messages", "responses"} {
		t.Run(api, func(t *testing.T) {
			var rounds atomic.Int32
			var reads []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				var body struct{ Tools []json.RawMessage }
				if json.Unmarshal(data, &body) != nil || !strings.Contains(string(data), "how much money do I have?") || !strings.Contains(string(data), "Barren Realms Elite") || strings.Contains(string(data), "untrusted preamble") {
					t.Error("bad conversation")
				}
				n := rounds.Add(1)
				if len(body.Tools) != 3-int(n) {
					t.Errorf("round %d has %d tools", n, len(body.Tools))
				}
				if n > 1 {
					if api == "responses" && !strings.Contains(string(data), "opaque") {
						t.Error("missing encrypted continuation")
					}
					resultType := map[string]string{"chat": `"role":"tool"`, "responses": `"type":"function_call_output"`, "messages": `"type":"tool_result"`}[api]
					if !strings.Contains(string(data), resultType) || !strings.Contains(string(data), "step1") || !strings.Contains(string(data), "36841") {
						t.Error("missing first result")
					}
				}
				if n == 3 {
					if !strings.Contains(string(data), "step2") || !strings.Contains(string(data), "Read unavailable") {
						t.Error("missing read error")
					}
					io.WriteString(w, strings.Replace(string(fixtures[api][Hints]), "Two steps east.", "36841 GM on hand.", 1))
					return
				}
				name := []string{"", "balance", "rules"}[n]
				if len(body.Tools) == 0 || !strings.Contains(string(body.Tools[0]), name) || !strings.Contains(string(body.Tools[0]), "additionalProperties") {
					t.Error("missing schema")
				}
				switch api {
				case "chat":
					fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"untrusted preamble","tool_calls":[{"type":"function","id":"step%d","function":{"name":"%s","arguments":"{}"}}]}}]}`, n, name)
				case "messages":
					fmt.Fprintf(w, `{"type":"message","role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"untrusted preamble"},{"type":"tool_use","id":"step%d","name":"%s","input":{}}]}`, n, name)
				case "responses":
					fmt.Fprintf(w, `{"status":"completed","output":[{"type":"reasoning","summary":[],"encrypted_content":"opaque"},{"type":"function_call","status":"completed","call_id":"step%d","name":"%s","arguments":"{}"}]}`, n, name)
				}
			}))
			defer server.Close()
			p := fixture(server.URL)
			p.API, p.CallBudget = api, 3
			r := router(t, p)
			tools := []HintTool{
				{"balance", "Read money", func(context.Context) (any, error) { reads = append(reads, "balance"); return wire{"gold": 36841}, nil }},
				{"rules", "Read guide", func(context.Context) (any, error) { reads = append(reads, "rules"); return nil, nil }},
			}
			got, err := r.GuidedHint(t.Context(), "bre-native", Scene{Question: "how much money do I have?", Panel: "private question"}, Skill{Title: "Barren Realms Elite", Instructions: "Use balance for money.", Tools: tools}, 3)
			if err != nil || got != "36841 GM on hand." || strings.Join(reads, ",") != "balance,rules" || rounds.Load() != 3 || r.Remaining(Hints) != 0 {
				t.Fatal(got, err, reads, rounds.Load())
			}
		})
	}
}

func TestHintToolBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, args, finish string
		budget             int
	}{
		{"open_console", "{}", "tool_calls", 2},
		{"balance", `{"player":7}`, "tool_calls", 2},
		{"balance", "null", "tool_calls", 2},
		{"balance", "{}", "length", 2},
		{"balance", "{}", "tool_calls", 1},
	} {
		p := fixture("https://fixture.invalid")
		p.CallBudget = tc.budget
		r := router(t, p)
		r.transport = replay(fmt.Sprintf(`{"choices":[{"finish_reason":%q,"message":{"role":"assistant","tool_calls":[{"type":"function","id":"id","function":{"name":%q,"arguments":%q}}]}}]}`, tc.finish, tc.name, tc.args))
		tools := []HintTool{{"balance", "Read money", func(context.Context) (any, error) { t.Fatal("unauthorized read"); return nil, nil }}}
		_, err := r.GuidedHint(t.Context(), "bre-native", Scene{Question: "money?", Panel: "private question"}, Skill{Title: "Barren Realms Elite", Instructions: "Use balance for money.", Tools: tools}, 3)
		if !errors.Is(err, ErrReply) || r.Remaining(Hints) != tc.budget-1 {
			t.Fatal(tc, err)
		}
	}
}
