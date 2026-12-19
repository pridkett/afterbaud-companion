package link

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/model"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHintToolAccess(t *testing.T) {
	type obj = map[string]any
	var revoked atomic.Bool
	var reads atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	for _, name := range []string{"afterbaud_get_permissions", "afterbaud_list_games", "custom.companion_skill", "custom.get_fuel", "custom.read_messages", "custom.open_console", "other.launch", "custom.needs_args", "custom.launch"} {
		spec := &mcp.Tool{Name: name, Description: "Read fuel", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name != "custom.launch"}}
		if name == "custom.needs_args" {
			spec.InputSchema = obj{"type": "object", "properties": obj{"player": obj{"type": "string"}}}
		}
		mcp.AddTool(server, spec, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, obj, error) {
			switch name {
			case "afterbaud_list_games", "afterbaud_get_permissions":
				games := []Game{{ID: "new-planet", Prefix: "custom.", Rights: []string{"read"}}, {ID: "other", Prefix: "other.", Rights: []string{"read"}}}
				if revoked.Load() {
					games = games[1:]
				}
				return nil, obj{"board_id": "board", "account_id": "user", "games": games}, nil
			case "custom.companion_skill":
				return nil, obj{"version": 1, "title": "Planet", "instructions": "Keep enough fuel for a return trip.", "tools": []string{"get_fuel", "get_fuel", "read_messages", "open_console", "needs_args", "launch", "other.launch", "companion_skill", "unknown"}}, nil
			case "custom.get_fuel":
				reads.Add(1)
				return nil, obj{"liters": 123}, nil
			default:
				t.Error("unexpected game call", name)
				return nil, nil, nil
			}
		})
	}
	board := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer board.Close()
	b, err := Connect(t.Context(), board.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if ids := b.SkillGames(); len(ids) != 1 || ids[0] != "new-planet" {
		t.Fatal("unexpected skill choices", ids)
	}
	legacy, err := b.Skill(t.Context(), "other")
	if err != nil || legacy.Title != "" || len(legacy.Tools) != 0 {
		t.Fatal("legacy worker gained tools", err)
	}
	skill, err := b.Skill(t.Context(), "new-planet")
	if err != nil || skill.Title != "Planet" || skill.Instructions == "" {
		t.Fatal(skill, err)
	}
	tools := skill.Tools
	if len(tools) != 1 || tools[0].Name != "get_fuel" || reads.Load() != 0 {
		t.Fatal("incorrect read capabilities")
	}
	var rounds atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		if !strings.Contains(body, "Keep enough fuel for a return trip.") || strings.Contains(body, "custom.") || strings.Contains(body, "test-key") || strings.Contains(body, "read_messages") {
			t.Error("invalid game context")
		}
		if rounds.Add(1) == 1 {
			if !strings.Contains(body, `"name":"get_fuel"`) || strings.Contains(body, "liters") {
				t.Error("wrong initial tools or prefetched state")
			}
			io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"fuel","type":"function","function":{"name":"get_fuel","arguments":"{}"}}]}}]}`)
			return
		}
		if !strings.Contains(body, `"role":"tool"`) || !strings.Contains(body, "123") {
			t.Error("missing read result")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"123 liters."}}]}`)
	}))
	defer provider.Close()
	router, err := model.New(model.Config{Profiles: map[string]model.Profile{"test": {Endpoint: provider.URL, Model: "test", Timeout: "5s", ContextBytes: 4096, MaxTokens: 100, CallBudget: 2}}, Tasks: map[model.Task]string{model.Hints: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	j := b.startHint(t.Context(), router, question{Game: "new-planet", Text: "How much fuel is left?", deadline: time.Now().Add(5 * time.Second)})
	defer j.stop()
	<-j.done
	if j.answer != "123 liters." || reads.Load() != 1 || rounds.Load() != 2 {
		t.Fatal(j.answer, reads.Load(), rounds.Load())
	}
	revoked.Store(true)
	if _, err := b.Skill(t.Context(), "new-planet"); err == nil {
		t.Fatal("loaded skill after revocation")
	}

	if _, err := tools[0].Read(t.Context()); err == nil || reads.Load() != 1 {
		t.Fatal("read despite grant loss")
	}
}
