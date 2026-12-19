package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAskAcrossGames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "private-key")
	t.Setenv("COMPANION_MODEL", "fixture")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_KEY", "")
	t.Setenv("COMPANION_MODEL_API", "chat")
	games := []link.Game{{ID: "bre-native", Prefix: "bre_", Rights: []string{"read"}}, {ID: "lord-native", Prefix: "lord_", Rights: []string{"read"}}, {ID: "disabled", Prefix: "other_", Rights: []string{"read"}}}
	var bre, lord, round atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, nil)
	for _, name := range []string{"afterbaud_get_permissions", "afterbaud_list_games", "bre_companion_skill", "lord_companion_skill", "other_companion_skill", "bre_get_realm_overview", "lord_get_warrior_status"} {
		spec := &mcp.Tool{Name: name, Description: "Read game status", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
		mcp.AddTool(server, spec, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, object, error) {
			switch name {
			case "afterbaud_get_permissions", "afterbaud_list_games":
				return nil, object{"board_id": "board", "account_id": "user", "games": games}, nil
			case "bre_companion_skill":
				return nil, object{"version": 1, "title": "BRE", "instructions": "Protect your grain.", "tools": []string{"get_realm_overview"}}, nil
			case "lord_companion_skill":
				return nil, object{"version": 1, "title": "LORD", "instructions": "Search the forest.", "tools": []string{"get_warrior_status"}}, nil
			case "bre_get_realm_overview":
				bre.Add(1)
				return nil, object{"turns_left": 7, "private": "unrelated"}, nil
			case "lord_get_warrior_status":
				lord.Add(1)
				return nil, object{"forest_fights": 5, "level": 2}, nil
			}
			t.Error("accessed disabled game")
			return nil, nil, nil
		})
	}
	mcp.AddTool(server, &mcp.Tool{Name: "afterbaud_get_agent_activity", InputSchema: inputs("game day?")}, func(_ context.Context, _ *mcp.CallToolRequest, in object) (*mcp.CallToolResult, object, error) {
		date := "2026-01-01"
		if in["game"] != "bre-native" {
			t.Error("wrong history game")
		}
		if in["day"] != nil {
			if in["day"] != "2025-12-31" {
				t.Error("incorrect prior board day")
			}
			date = "2025-12-31"
		}
		return nil, object{"day": date, "games": []object{{"game": "bre-native", "player": "unrelated", "reports": []object{{"reported_at": date + "T10:00:00Z", "status": "paused", "summary": "unrelated", "turns_remaining": 4}}}}}, nil
	})
	board := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer board.Close()
	if err := profile.Create("home", profile.Profile{BoardID: "board", AccountID: "user", KeyRef: "env:AFTERBAUD_MCP_TOKEN", Endpoint: board.URL, Games: []string{"bre-native", "lord-native"}}); err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body := string(data)
		if strings.Contains(body, "disabled") || strings.Contains(body, "private-key") || strings.Contains(body, "unrelated") {
			t.Error("out-of-scope data")
		}
		call := func(tool string) {
			fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"%s","type":"function","function":{"name":"%s","arguments":"{}"}}]}}]}`, tool, tool)
		}
		switch round.Add(1) {
		case 1:
			if !strings.Contains(body, "get_daily_status") || !strings.Contains(body, "lord-native") || strings.Contains(body, "grain") {
				t.Error("expected catalog only")
			}
			call("get_daily_status")
			return
		case 2:
			if !strings.Contains(body, "turns_left") || !strings.Contains(body, "forest_fights") {
				t.Error("missing daily counters")
			}
		case 3:
			call("game_2")
			return
		case 4:
			if !strings.Contains(body, "Search the forest") || strings.Contains(body, "Protect your grain") || !strings.Contains(body, "get_warrior_status") {
				t.Error("wrong worker tools")
			}
			call("game_2_read_1")
			return
		case 5:
			if !strings.Contains(body, "forest_fights") {
				t.Error("missing selected report")
			}
		case 6:
			if !strings.Contains(body, "Protect your grain") || strings.Contains(body, "lord-native") || strings.Contains(body, "get_daily_status") {
				t.Error("game override leaked other games")
			}
			call("companion_recent_activity")
			return
		case 7:
			if !strings.Contains(body, "2025-12-31") || !strings.Contains(body, "turns_left_at_checkout") {
				t.Error("missing recent activity")
			}
		default:
			t.Error("unexpected model call")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"Ready."}}]}`)
	}))
	defer provider.Close()
	t.Setenv("COMPANION_MODEL_URL", provider.URL)
	for _, args := range [][]string{{"ask", "Who has turns left?"}, {"ask", "Can I fight in LORD?"}, {"ask", "--game", "bre-native", "Did I play yesterday?"}} {
		var out bytes.Buffer
		if err := dispatch(t.Context(), args, display{Writer: &out, width: 80}); err != nil || out.String() != "Ready.\n" {
			t.Fatal(args, err, out.String())
		}
	}
	if err := run(t.Context(), []string{"ask", "--game", "disabled", "What is left?"}); err == nil {
		t.Fatal("accepted disabled game")
	}
	if round.Load() != 7 || bre.Load() != 1 || lord.Load() != 2 {
		t.Fatal(round.Load(), bre.Load(), lord.Load())
	}
}
