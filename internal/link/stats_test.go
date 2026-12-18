package link

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/model"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPlayerQuestions(t *testing.T) {
	type obj = map[string]any
	server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, nil)
	games := []Game{{ID: "bre-native", Prefix: "bre_", Rights: []string{"read"}}, {ID: "lord-native", Prefix: "lord_", Rights: []string{"read"}}}
	var reads atomic.Int32
	for name, out := range map[string]obj{
		"afterbaud_get_permissions": {"board_id": "board", "account_id": "player", "games": games},
		"afterbaud_list_games":      {"games": games},
		"bre_companion_stats":       {"gold": 161081, "bank": 0, "unrelated": 42},
		"lord_companion_stats":      {"xp": 345},
	} {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, in obj) (*mcp.CallToolResult, obj, error) {
			if len(in) != 0 {
				t.Error("unexpected arguments")
			}
			if strings.HasSuffix(name, "_stats") {
				reads.Add(1)
			}
			return nil, out, nil
		})
	}
	web := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer web.Close()
	b, err := Connect(t.Context(), web.URL, "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ask := func(game, text string, scene model.Scene, want string) {
		t.Helper()
		j := b.startHint(t.Context(), nil, question{Game: game, Text: text, Scene: scene, deadline: time.Now().Add(time.Second)})
		defer j.stop()
		<-j.done
		if !strings.Contains(j.answer, want) {
			t.Fatalf("%q got %q", text, j.answer)
		}
	}
	ask("bre-native", "how much money do I have?", model.Scene{}, "161081 on hand")
	ask("lord-native", "how many XP do I have?", model.Scene{}, "345")
	ask("bre-native", "gold?", model.Scene{Panel: "Spending Menu", Objects: []model.Object{{Name: "gold", Action: "0"}}}, "Current gold: 0")
	if reads.Load() != 2 {
		t.Fatal(reads.Load())
	}
	s := model.Scene{Question: "What should I buy?"}
	if b.playerAdvice(t.Context(), "bre-native", &s) != "" || s.Stats["gold"] != 161081 || len(s.Stats) != 2 {
		t.Fatal(s)
	}
	b.selected = []string{"lord-native"}
	ask("bre-native", "gold?", model.Scene{}, "No player stats")
	if reads.Load() != 3 {
		t.Fatal("queried an unselected game")
	}
}
