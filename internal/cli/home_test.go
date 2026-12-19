package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHomeTerminal(t *testing.T) {
	bin := os.Getenv("COMPANION_DASHBOARD_TEST_BIN")
	if bin == "" {
		t.Skip("run scripts/check.sh to exercise the built binary")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMPANION_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("AFTERBAUD_MCP_TOKEN", "first-key")
	var starts, leaves, calls atomic.Int32
	var multi atomic.Bool
	board := boardFixture(t, "north", func(server *mcp.Server) {
		for name, fields := range bridgeInputs {
			mcp.AddTool(server, &mcp.Tool{Name: name, InputSchema: inputs(fields)}, func(_ context.Context, _ *mcp.CallToolRequest, in object) (*mcp.CallToolResult, object, error) {
				games := []string{"exultimate"}
				if multi.Load() {
					games = append(games, "pit")
				}
				switch name {
				case "afterbaud_companion_register":
					if in["name"] != "Companion" || fmt.Sprint(in["games"]) != fmt.Sprint(games) {
						t.Error("wrong helper name")
					}
					starts.Add(1)
				case "afterbaud_companion_leave":
					leaves.Add(1)
				case "afterbaud_companion_reply":
					t.Error("unexpected reply")
				}
				return nil, object{"version": 1, "instance_id": "one", "lease": "private", "games": games, "renew_seconds": 1, "expires_seconds": 4, "cursor": "1"}, nil
			})
		}
	})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"Two steps east."}}]}`)
	}))
	defer model.Close()
	t.Setenv("COMPANION_MODEL", "local-hints")
	t.Setenv("COMPANION_MODEL_URL", model.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	exercise := func(script string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "agentterm", "run", "--profile", "ansi", "--dir", root, "--out", root, "--env", "HOME="+root, "--env", "XDG_CONFIG_HOME="+root,
			"--env", "AFTERBAUD_MCP_TOKEN=first-key", "--env", "AFTERBAUD_MCP_URL="+board.url,
			"--env", "COMPANION_MODEL=local-hints", "--env", "COMPANION_MODEL_URL="+model.URL, "--", bin)
		cmd.Args = append(cmd.Args, args...)
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	exercise(`wait Set up a player profile
keys d
wait OFFLINE DEMO
keys q
wait GET STARTED
keys enter
wait New profile name
type home
keys enter
wait Board URL
keys enter
wait Paste player key
keys enter
wait Games:
type 1
keys enter
wait Provider:
keys enter
wait Listening for Exultimate
expect available
keys s
wait Confirm
keys y
wait Listen for this game
expect home
expect local-hints
expect Press F2 in graphics mode
keys t
wait Send one test prompt
keys n
wait Test model
keys t
wait Send one test prompt
keys y
wait Press Enter to return
expect Model check passed
keys enter
wait Listen for this game
keys g
wait GAME ACCESS
wait [Enter] Back
expect exultimate
expect Board
keys enter
wait Listen for this game
keys enter
wait Listening for Exultimate
expect available
keys p
wait Confirm
keys y
wait HELPER  /  paused
keys r
wait Confirm
keys y
wait Listening for Exultimate
keys s
wait Confirm
keys y
wait Listen for this game
keys enter
wait Listening for Exultimate
keys q
wait-exit
`)
	if starts.Load() != 4 || leaves.Load() != 4 || calls.Load() != 1 {
		t.Fatal("unexpected registrations, departures or model calls", starts.Load(), leaves.Load(), calls.Load())
	}
	if state, err := service.Control(ctx, "home", "status"); err != nil || state != "stopped" {
		t.Fatal(state, err)
	}

	p, err := profile.Load("home")
	if err != nil {
		t.Fatal(err)
	}
	p.Games = []string{"exultimate", "pit"}
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	multi.Store(true)
	exercise(`wait Listening for all enabled games
keys a
wait Question (Enter to cancel)
type What can I play?
keys enter
wait Press Enter to return
expect Two steps east.
keys enter
wait Listening for all enabled games
keys q
wait-exit
`)
	if starts.Load() != 5 || leaves.Load() != 5 || calls.Load() != 2 {
		t.Fatal("question restarted the helper or used unexpected calls", starts.Load(), leaves.Load(), calls.Load())
	}
	exercise(`wait CHOOSE A PROFILE
expect home
type default
keys enter
wait CHOOSE A GAME
expect exultimate
expect pit
type 3
keys enter
wait Choose one of the listed options
type 2
keys enter
wait No pending action.
wait-exit
`, "journal", "--character", "Fir")
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Init(path, false); err != nil {
		t.Fatal(err)
	}
	setAutoListen := func(enabled bool) {
		t.Helper()
		data := fmt.Sprintf("[dashboard]\nauto_listen = %t\n", enabled)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	setAutoListen(false)
	exercise(`wait Listen for all games
keys enter
wait Listening for all enabled games
keys q
wait-exit
`)
	setAutoListen(true)
	ready := make(chan bool, 1)
	done := make(chan error, 1)
	go func() {
		done <- service.Run(ctx, "home", func(ctx context.Context, status func(string)) error {
			status("available")
			ready <- true
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	await(t, ready)
	exercise(`wait Listening for all enabled games
expect default
keys s
wait Confirm
keys y
wait Listen for all games
keys b
wait Helper keeps running
expect home
keys q
wait-exit
`)
	if state, err := service.Control(ctx, "home", "status"); err != nil || state != "available" {
		t.Fatal("stopped a separate helper", state, err)
	}
	if _, err := service.Control(ctx, "home", "stop"); err != nil {
		t.Fatal(err)
	}
	if err := await(t, done); err != nil {
		t.Fatal(err)
	}
}
