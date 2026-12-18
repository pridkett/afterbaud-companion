package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"afterbaud-companion/internal/link"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type object = map[string]any

func inputs(text string) object {
	props := object{}
	var required []string
	for _, item := range strings.Fields(text) {
		name, kind, _ := strings.Cut(item, ":")
		if kind == "" {
			kind = "string"
		}
		if !strings.HasSuffix(name, "?") {
			required = append(required, name)
		}
		field := object{"type": kind}
		if kind == "array" {
			field["items"] = object{"type": "string"}
		}
		props[strings.TrimSuffix(name, "?")] = field
	}
	schema := object{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

var bridgeInputs = map[string]string{
	"afterbaud_companion_register": "version:integer name games?:array",
	"afterbaud_companion_sync":     "version:integer instance_id lease cursor? status",
	"afterbaud_companion_reply":    "version:integer instance_id lease invite generation:integer question_id reply_id text",
	"afterbaud_companion_leave":    "version:integer instance_id lease",
}

func TestCatalogContracts(t *testing.T) {
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "fixture-key")
	games := []link.Game{}
	for _, id := range []string{"summit", "offline", "drift", "thepit", "observer", "ambiguous", "@board"} {
		rights := []string{"read", "write"}
		if id == "observer" || id == "@board" {
			rights = rights[:1]
		}
		games = append(games, link.Game{ID: id, Prefix: "game_" + id + ".", Rights: rights})
	}
	games = append(games, link.Game{ID: "kitty-planets", Prefix: "planets_", Rights: []string{"read", "write"}})
	server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, &mcp.ServerOptions{PageSize: 5})
	tool := func(name, fields string) {
		mcp.AddTool(server, &mcp.Tool{Name: name, InputSchema: inputs(fields)}, func(_ context.Context, _ *mcp.CallToolRequest, _ object) (*mcp.CallToolResult, object, error) {
			switch name {
			case "afterbaud_get_permissions":
				return nil, object{"board_id": "board", "account_id": "player", "games": games}, nil
			case "afterbaud_list_games":
				return nil, object{"games": games, "terminal_only": []object{{"id": "dos", "name": "Legacy\x1b[0m", "prefix": "game_summit.", "permissions": []string{"write"}}}}, nil
			}
			t.Errorf("unsolicited call to %s", name)
			return nil, object{}, nil
		})
	}
	tool("afterbaud_get_permissions", "")
	tool("afterbaud_list_games", "")
	for name, fields := range bridgeInputs {
		tool(name, fields)
	}
	tool("afterbaud_get_agent_activity", "game? day?")
	tool("afterbaud_game_presence", "game?")
	tool("afterbaud_report_game", "game status summary harness? model? feedback? turns_remaining?:integer")
	const step = "session step:integer compact?:boolean"
	for _, id := range []string{"summit", "thepit", "drift", "ambiguous"} {
		prefix := "game_" + id + "."
		tool(prefix+"open_console", "new_only?:boolean existing_only?:boolean")
		tool(prefix+"close_console", "session")
		input := "session step:integer expect_prompt keys"
		if id == "drift" {
			input = "session step:integer keys"
		}
		tool(prefix+"console_input", input)
		tool(prefix+"enter_arena", step)
		if id == "thepit" {
			tool(prefix+"fight_trainee", "target")
			continue
		}
		tool(prefix+"fight_trainee", step)
		if id == "ambiguous" {
			tool(prefix+"visit_forest", step)
			tool(prefix+"look_for_trouble", step)
		}
	}
	tool("game_observer.get_ship", "")
	tool("planets_report", "offset?:integer")
	tool("planets_draft_hold", "ship:integer action_id expected_revision")
	tool("planets_look", "")
	tool("planets_wait", "since events?:array timeout_ms?:integer")
	tool("planets_advise", "action_id expected_revision text")
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer srv.Close()
	t.Setenv("AFTERBAUD_MCP_URL", srv.URL)
	var out bytes.Buffer
	run := func(args ...string) error { return dispatch(t.Context(), args, display{Writer: &out, width: 80}) }
	if err := run("scan"); err != nil {
		t.Fatal(err)
	}
	catalog := out.String()
	for _, want := range []string{
		"summit  game_summit.  read,write  advice=board solo=thepit sharing=no reporting=yes",
		"dos  terminal only  advice=no solo=no sharing=no reporting=no  Legacy?[0m",
		"observer  game_observer.  read  advice=board solo=no sharing=no reporting=no",
		"offline  game_offline.  read,write  advice=board solo=no sharing=no reporting=yes  worker unavailable",
		"kitty-planets  planets_  read,write  advice=board+listen(kitty-planets) solo=kitty-planets sharing=no reporting=yes",
		"schema drift",
	} {
		if !strings.Contains(catalog, want) {
			t.Errorf("missing %q in %s", want, catalog)
		}
	}
	if strings.Count(catalog, "solo=thepit") != 1 || strings.Contains(catalog, "@board") || strings.Contains(catalog, "\x1b") {
		t.Fatal(catalog)
	}
	if err := run("init", "-headless", "-games", "dos"); err == nil {
		t.Fatal("terminal-only grant")
	}
	if err := run("init", "-headless", "-games", "summit,thepit,drift,ambiguous,offline,observer"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"thepit", "drift", "ambiguous", "offline", "observer", "dos"} {
		if err := run("play", "-deterministic", "-game", id, "-character", "Hero"); err == nil {
			t.Fatal("accepted", id)
		}
	}
	for _, arg := range []string{"-buy-region", "-ship=Scout", "-food-planet-credits=1000", "-trade"} {
		if err := run("play", "-deterministic", "-game", "summit", "-character", "Hero", arg); err == nil {
			t.Fatal("cross-game permission", arg)
		}
	}
}
