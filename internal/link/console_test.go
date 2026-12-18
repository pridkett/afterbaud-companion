package link

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPrivateSeatsAndToolBinding(t *testing.T) {
	type obj = map[string]any
	s := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	var hide atomic.Bool
	var consoleCalls atomic.Int32
	for _, name := range []string{"afterbaud_get_permissions", "afterbaud_list_games", "afterbaud_game_presence", "arena.open_console", "arena.announce"} {
		mcp.AddTool(s, &mcp.Tool{Name: name}, func(ctx context.Context, _ *mcp.CallToolRequest, in obj) (*mcp.CallToolResult, obj, error) {
			switch name {
			case "afterbaud_get_permissions", "afterbaud_list_games":
				return nil, obj{"board_id": "board", "account_id": "player", "games": []Game{{ID: "pit", Prefix: "arena.", Rights: []string{"read", "write"}}}}, nil
			case "afterbaud_game_presence":
				if hide.Load() {
					return nil, obj{"game": in["game"], "players": []obj{{"alias": "identical"}}}, nil
				}
				return nil, obj{"game": in["game"], "self": obj{"terminal": true, "console": false}}, nil
			case "arena.open_console":
				consoleCalls.Add(1)
				return nil, obj{"new": in["new_only"]}, nil
			}
			t.Error("called unexpected tool")
			return nil, nil, errors.New("unexpected")
		})
	}
	web := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer web.Close()
	ctx := t.Context()
	b, err := Connect(ctx, web.URL, "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if x, err := b.Presence(ctx, "pit"); err != nil || !x.Terminal || x.Console {
		t.Fatal(x, err)
	}
	hide.Store(true)
	if _, err := b.Presence(ctx, "pit"); err == nil {
		t.Fatal("legacy roster accepted")
	}
	if !json.Valid(b.GameSchema("pit", "open_console")) || b.GameSchema("pit", "missing") != nil {
		t.Fatal("wrong schema")
	}
	var out struct{ New bool }
	in := json.RawMessage(`{"new_only":true}`)
	if err := b.ConsoleCall(ctx, "pit", "announce", in, &out); !errors.Is(err, ErrDeclined) {
		t.Fatal("allowed non-console tool")
	}
	if err := b.ConsoleCall(ctx, "other", "open_console", in, &out); !errors.Is(err, ErrDeclined) {
		t.Fatal("wrong game")
	}
	if err := b.ConsoleCall(ctx, "pit", "open_console", in, &out); err != nil || !out.New || consoleCalls.Load() != 1 {
		t.Fatal(err)
	}
}
