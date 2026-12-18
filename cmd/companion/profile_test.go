package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fixture struct {
	url                 string
	listed, permissions atomic.Int32
}

func boardFixture(t *testing.T, board string) *fixture {
	t.Helper()
	f := new(fixture)
	type obj = map[string]any
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		account := "player"
		games := []link.Game{
			{ID: "exultimate", Prefix: "game_custom.", Rights: []string{"read", "write"}},
			{ID: "pit", Prefix: "pit_", Rights: []string{"read"}},
			{ID: "offline", Prefix: "offline_", Rights: []string{"read"}},
		}
		key := r.Header.Get("Authorization")
		switch key {
		case "Bearer first-key", "Bearer rotated-key", "Bearer operator-key":
		case "Bearer admin-key":
			games = append(games, link.Game{ID: "@board", Prefix: "board_", Rights: []string{"admin-read"}})
		case "Bearer reflected-key":
			games[0].Prefix = "game_reflected-key."
		case "Bearer changed-key":
			account = "other"
		case "Bearer revoked-key":
			games = games[1:]
		default:
			t.Error("unexpected credential")
		}
		server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, &mcp.ServerOptions{PageSize: 2})
		tool := func(name string, result func() obj) {
			mcp.AddTool(server, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, _ obj) (*mcp.CallToolResult, obj, error) {
				return nil, result(), nil
			})
		}
		tool("afterbaud_get_permissions", func() obj {
			f.permissions.Add(1)
			return obj{"board_id": board, "account_id": account, "games": games, "limits": obj{"user_and_key_limits_advisory": key == "Bearer operator-key"}}
		})
		tool("afterbaud_list_games", func() obj {
			f.listed.Add(1)
			return obj{"games": games}
		})
		for _, name := range []string{"game_custom.look", "game_custom.advise", "game_custom.wait", "pit_open_console", "pit_close_console", "pit_take_turn"} {
			tool(name, func() obj { t.Errorf("discovery invoked %s", name); return obj{} })
		}
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func TestBoardProfiles(t *testing.T) {
	ctx := t.Context()
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "first-key")
	t.Setenv("BOARD_TWO", "first-key")
	first, second := boardFixture(t, "north"), boardFixture(t, "south")
	var out bytes.Buffer
	if err := setup(ctx, nil, strings.NewReader(first.url+"\n\nexultimate\n"), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"game_custom.", "advice tools", "unsupported game", "worker unavailable", "Saved player profile"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s in %s", want, out.String())
		}
	}
	args := []string{"init", "-profile", "second", "-headless", "-url", second.url, "-games", "pit", "-key-ref", "env:BOARD_TWO"}
	if err := run(ctx, args); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, args); err == nil {
		t.Fatal("overwrote a profile")
	}
	if err := run(ctx, []string{"scan", "-profile", "second"}); err != nil {
		t.Fatal(err)
	}
	secondBoard, _, err := openBoard(ctx, "second")
	if err != nil {
		t.Fatal(err)
	}
	defer secondBoard.Close()
	if secondBoard.Enabled("exultimate") || !secondBoard.Enabled("pit") {
		t.Fatal("profile selection ignored")
	}
	dir, err := profile.Dir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "board-default.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("first-key")) || strings.Contains(out.String(), "first-key") {
		t.Fatal("credential leaked")
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("profile permissions")
	}
	t.Setenv("AFTERBAUD_MCP_URL", second.url)
	t.Setenv("AFTERBAUD_MCP_TOKEN", "rotated-key")
	b, p, err := openBoard(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if p.BoardID != "north" || p.AccountID != "player" || !b.Enabled("exultimate") || b.Enabled("pit") || !b.UsesKey("rotated-key") || !b.HasTool("pit_take_turn") {
		t.Fatal("profile lost binding, selection, rotated key or paginated tools")
	}
	if first.permissions.Load() != 2 || first.listed.Load() != 2 {
		t.Fatal("expected only discovery calls on setup and reconnect")
	}
	other := *p
	other.Endpoint = second.url
	if _, err := link.ConnectProfile(ctx, other); !errors.Is(err, link.ErrIdentity) {
		t.Fatalf("swapped boards: %v", err)
	}
	for key, want := range map[string]error{"changed-key": link.ErrIdentity, "admin-key": link.ErrOperator, "operator-key": link.ErrOperator} {
		t.Setenv("AFTERBAUD_MCP_TOKEN", key)
		if err := run(ctx, []string{"scan"}); !errors.Is(err, want) {
			t.Errorf("expected %v, got %v", want, err)
		}
	}
	if first.listed.Load() != 2 {
		t.Fatal("discovery continued after rejection")
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "reflected-key")
	if err := setup(ctx, []string{"-headless", "-profile", "unsafe", "-games", "pit"}, nil, &out); err == nil || strings.Contains(out.String()+err.Error(), "reflected-key") {
		t.Fatal("unsafe board metadata")
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "revoked-key")
	revoked, _, err := openBoard(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer revoked.Close()
	if revoked.Enabled("exultimate") || !strings.Contains(strings.Join(revoked.Catalog(), " "), "missing grant") {
		t.Fatal("stale grant")
	}
}

func TestLegacyBoard(t *testing.T) {
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "first-key")
	t.Setenv("AFTERBAUD_MCP_URL", boardFixture(t, "").url)
	if err := run(t.Context(), []string{"scan"}); err != nil {
		t.Fatal(err)
	}
	if err := setup(t.Context(), []string{"-headless", "-games", "pit"}, nil, io.Discard); err == nil {
		t.Fatal("saved unverified identity")
	}
	if err := run(t.Context(), []string{"scan", "-profile", "missing"}); err == nil {
		t.Fatal("explicit missing profile fell back to env")
	}
}
