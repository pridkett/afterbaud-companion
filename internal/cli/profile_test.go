package cli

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

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fixture struct {
	url                 string
	listed, permissions atomic.Int32
}

func boardFixture(t *testing.T, board string, extras ...func(*mcp.Server)) *fixture {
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
		for _, add := range extras {
			add(server)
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
	if err := setup(ctx, nil, strings.NewReader(first.url+"\n\nexultimate\n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "CHOOSE GAMES") {
		t.Fatal("missing game menu")
	}
	// Detailed tool diagnostics remain available through scan.
	catalog, err := link.Connect(ctx, first.url, "first-key")
	if err != nil {
		t.Fatal(err)
	}
	showCatalog(display{Writer: &out, width: 80}, catalog)
	catalog.Close()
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
	if first.permissions.Load() != 3 || first.listed.Load() != 3 {
		t.Fatal("expected only discovery calls on setup and reconnect")
	}
	other := *p
	other.Endpoint = second.url
	if _, err := link.ConnectProfile(ctx, other); !errors.Is(err, link.ErrIdentity) {
		t.Fatalf("swapped boards: %v", err)
	}
	for key, want := range map[string]error{"changed-key": link.ErrIdentity, "admin-key": link.ErrOperator, "operator-key": link.ErrOperator} {
		t.Setenv("AFTERBAUD_MCP_TOKEN", key)
		if err := run(ctx, []string{"scan", "--profile", "default"}); !errors.Is(err, want) {
			t.Errorf("expected %v, got %v", want, err)
		}
	}
	if first.listed.Load() != 3 {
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

func TestPasteAndPickGames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("AFTERBAUD_MCP_URL", "")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "")
	f := boardFixture(t, "north")
	var out bytes.Buffer
	start := func(input string) error {
		return setup(t.Context(), []string{"--profile", "home"}, strings.NewReader(f.url+"\n"+input), &out)
	}
	path, err := config.PlayerKeyPath("home")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"admin-key\n", "first-key\n"} {
		if err := start(input); err == nil {
			t.Fatal("saved rejected or canceled setup")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("left a key behind")
		}
	}
	if err := start("first-key\n99\n1, 2\n\n"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"localhost:8080/mcp", "Paste player key (hidden)", "1.   exultimate", "2.   pit", "scan --profile home"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("key permissions")
	}
	dir, err := profile.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "board-home.json"))
	if err != nil || bytes.Contains(data, []byte("first-key")) || strings.Contains(out.String(), "first-key") {
		t.Fatal("key exposed")
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "changed-key")
	b, p, err := openBoard(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !b.UsesKey("first-key") || !b.Enabled("exultimate") || !b.Enabled("pit") || b.Enabled("offline") {
		t.Fatal("wrong key or games")
	}
	if _, err := profile.EndpointSecret(t.Context(), p.KeyRef, "https://other.example/mcp"); err == nil {
		t.Fatal("key sent to another board")
	}
	if err := start("rotated-key\nall\n"); err == nil {
		t.Fatal("replaced profile")
	}
	if key, err := config.PlayerKey("home", f.url); err != nil || key != "first-key" {
		t.Fatal("replaced saved key")
	}
}

func TestInitHintsModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, name := range []string{"COMPANION_CONFIG", "AFTERBAUD_MCP_URL", "AFTERBAUD_MCP_TOKEN", "COMPANION_MODEL_URL", "COMPANION_MODEL", "COMPANION_MODEL_KEY", "COMPANION_MODELS"} {
		t.Setenv(name, "")
	}
	f := boardFixture(t, "north")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer model-secret" {
			t.Error("incorrect model key")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"East."}}]}`)
	}))
	defer server.Close()

	start := func(input string) string {
		t.Helper()
		var out bytes.Buffer
		if err := setup(t.Context(), []string{"--profile", "home"}, strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"first-key", "model-secret"} {
			if strings.Contains(out.String(), secret) {
				t.Fatal("setup exposed a credential")
			}
		}
		return out.String()
	}
	got := start(f.url + "\nfirst-key\n1\n9\n4\nhttp://remote.example\n" + server.URL + "\n1\nbad id\nsmall\nfirst-key\nmodel-secret\n")
	for _, want := range []string{"LLM FOR GAME HINTS", "Ollama", "LM Studio", "OpenAI", "Choose 1 through 6", "HTTPS", "without spaces", "separate model API key", "model check"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
	path, _ := config.Path()
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("settings must be private")
	}
	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte("first-key")) {
		t.Fatal("unexpected player key in model config")
	}
	if calls.Load() != 0 {
		t.Fatal("init sent a model request")
	}
	if err := run(t.Context(), []string{"model", "check"}); err != nil || calls.Load() != 1 {
		t.Fatal("saved model failed check", err)
	}
	if !strings.Contains(start("\n"), "Keep current settings") {
		t.Fatal("missing keep option")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed saved settings on Enter")
	}
	if !strings.Contains(start("3\ngpt-4o-mini\n\nmodel-secret\n"), "needs an API key") {
		t.Fatal("missing OpenAI key accepted")
	}
	for input, target := range map[string]string{
		"4\nhttps://proxy.example\n2\nexample\nmodel-secret\n":          "https://proxy.example/v1/responses",
		"4\nhttps://proxy.example/v1/messages\nexample\nmodel-secret\n": "https://proxy.example/v1/messages",
		"5\nexample\nmodel-secret\n":                                    "https://api.anthropic.com/v1/messages",
	} {
		if !strings.Contains(start(input), "POST "+target) {
			t.Fatal("missing endpoint preview", target)
		}
		if got := render(t, []string{"model", "show"}, false, 80); !strings.Contains(got, target) {
			t.Fatal("preview differed from saved route", target)
		}
	}
	start("1\nllama3.2:3b\n\n")
	cfg, err := config.Load()
	if err != nil || cfg.ModelName != "llama3.2:3b" || cfg.ModelURL != "http://localhost:11434/v1/chat/completions" || cfg.ModelKey.Ref() != "" {
		t.Fatal("wrong local model or old key retained")
	}
	t.Setenv("COMPANION_MODELS", "named.json")
	if !strings.Contains(start(""), "COMPANION_MODELS") || f.permissions.Load() != 1 || calls.Load() != 1 {
		t.Fatal("unexpected setup or network request on rerun")
	}
}
