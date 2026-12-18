package link

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHintToolAccess(t *testing.T) {
	type obj = map[string]any
	var revoked atomic.Bool
	var reads atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	for _, name := range []string{"afterbaud_get_permissions", "afterbaud_list_games", "custom.get_realm_balances", "custom.read_messages", "custom.open_console", "other.get_player_guide", "custom.get_realm_overview", "custom.get_player_guide"} {
		spec := &mcp.Tool{Name: name, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name != "custom.get_player_guide"}}
		if name == "custom.get_realm_overview" {
			spec.InputSchema = obj{"type": "object", "properties": obj{"player": obj{"type": "string"}}}
		}
		mcp.AddTool(server, spec, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, obj, error) {
			switch name {
			case "afterbaud_list_games", "afterbaud_get_permissions":
				games := []Game{{ID: "bre-native", Prefix: "custom.", Rights: []string{"read"}}, {ID: "other", Prefix: "other.", Rights: []string{"read"}}}
				if revoked.Load() {
					games = games[1:]
				}
				return nil, obj{"board_id": "board", "account_id": "user", "games": games}, nil
			case "custom.get_realm_balances":
				reads.Add(1)
				return nil, obj{"gold": 2000000000, "bank": 2000000000, "secret": "hidden"}, nil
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
	tools := b.hintTools("bre-native")
	if len(tools) != 1 || tools[0].Name != "get_realm_balances" || reads.Load() != 0 {
		t.Fatal("incorrect read capabilities")
	}
	result, err := tools[0].Read(t.Context())
	data, _ := json.Marshal(result)
	if err != nil || string(data) != `{"bank":2000000000,"gold_on_hand":2000000000,"total":4000000000}` {
		t.Fatal(string(data), err)
	}
	revoked.Store(true)
	if _, err := tools[0].Read(t.Context()); err == nil || reads.Load() != 1 {
		t.Fatal("read despite grant loss")
	}
}
