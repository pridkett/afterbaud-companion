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

func TestStructuredInstallationBinding(t *testing.T) {
	type obj = map[string]any
	var calls atomic.Int32
	s := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	for _, name := range []string{"afterbaud_get_permissions", "afterbaud_list_games", "sector.get_ship", "sector.operator_edit", "sector.console_input", "sector.second_get_ship"} {
		mcp.AddTool(s, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, _ obj) (*mcp.CallToolResult, obj, error) {
			switch name {
			case "afterbaud_get_permissions", "afterbaud_list_games":
				return nil, obj{"board_id": "board", "account_id": "player", "games": []Game{{ID: "custom", Prefix: "sector.", Rights: []string{"read"}}, {ID: "other", Prefix: "sector.second_", Rights: []string{"read"}}}}, nil
			case "sector.get_ship":
				calls.Add(1)
				return nil, obj{"revision": "r1"}, nil
			default:
				t.Error("called unexpected tool")
				return nil, obj{}, nil
			}
		})
	}
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer server.Close()
	b, err := Connect(t.Context(), server.URL, "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var result struct{ Revision string }
	for _, name := range []string{"operator_edit", "console_input", "second_get_ship", "absent", "sector.get_ship"} {
		if b.StructuredCall(t.Context(), "custom", name, json.RawMessage("{}"), &result) != ErrDeclined {
			t.Fatal(name)
		}
	}
	if err := b.StructuredCall(t.Context(), "custom", "get_ship", json.RawMessage("{}"), &result); err != nil || calls.Load() != 1 || result.Revision != "r1" {
		t.Fatal(result, err)
	}
}
