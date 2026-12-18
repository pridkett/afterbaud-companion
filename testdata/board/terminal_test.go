package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pridkett/bbs-common/doorctx"
)

const pitScript = `
wait Ask companion
type ?1
wait Question >
type draft-secret
wait draft-secret
keys esc
wait Ask companion
type ?1
wait Question >
type Where now?
keys enter
wait Try the gate.
keys enter
wait Ask companion
type X
wait-exit
`
const exScript = `
wait-images 1
sleep 800ms
keys enter
sleep 400ms
keys enter
sleep 400ms
keys n
sleep 800ms
keys f2
sleep 600ms
keys 1
sleep 600ms
keys enter
type /ask Where now?
keys enter
sleep 4s
keys f2
sleep 550ms
keys q
sleep 250ms
keys y
wait-exit
`

func TestPrivatePairingTerminal(t *testing.T) {
	t.Run("ansi", func(t *testing.T) {
		f := newFixture(t, "thepit")
		f.play(t, "ansi", pitScript, "--dir", f.game.Directory)
	})
	t.Run("kitty", func(t *testing.T) {
		f := newFixture(t, "exultimate",
			"EXULTIMATE_WORLD_SOCKET=bg.sock", "EXULTIMATE_OBSERVE_SOCKET=assist.sock",
			"EXULTIMATE_AGENT_ASSIST=1", "EXULTIMATE_AGENT_PLAY=1",
			"EXULTIMATE_DATA="+os.Getenv("EXULTIMATE_DATA"))
		// Own the world process so failures cannot leave a detached server.
		world := exec.Command(f.game.Command[0], "world", "--socket", "bg.sock",
			"--at", "1056,2144", "--no-opening", "--agent-assist", "--agent-play",
			"--observe-socket", "assist.sock", "--agent-board", f.boardID, "--agent-world", f.game.ID)
		world.Dir = f.game.Directory
		world.Env = f.game.Env
		startProcess(t, world)
		for deadline := time.Now().Add(10 * time.Second); ; {
			if _, err := os.Stat(filepath.Join(world.Dir, "bg.sock")); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("world not ready")
			}
			time.Sleep(100 * time.Millisecond)
		}
		f.play(t, "kitty", exScript, "play", "--world", "bg.sock")
	})
}

func (f *fixtureBoard) play(t *testing.T, profile, script string, gameArgs ...string) {
	t.Helper()
	f.setup(t)
	var calls, answers atomic.Int64
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		checkModelRequest(t, r, f.token)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Try the gate."}}]}`)
	}))
	t.Cleanup(model.Close)
	f.startHelper(t, "North", model.URL)
	f.observe = func(link *doorctx.CompanionLink) *doorctx.CompanionLink {
		return f.meter(t, link, &answers)
	}
	out := t.TempDir()
	args := []string{"run", "--profile", profile, "--dir", f.game.Directory, "--out", out,
		"--env", "RENEGADE_CONTEXT=" + f.launch(t, profile == "kitty")}
	if profile == "kitty" {
		args = append(args, "--cols", "100", "--rows", "30", "--cell", "10x20")
	}
	for _, v := range f.game.Env {
		args = append(args, "--env", v)
	}
	args = append(args, "--", f.game.Command[0])
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agentterm", append(args, gameArgs...)...)
	cmd.Env = []string{"HOME=" + out, "XDG_CONFIG_HOME=" + out, "TMPDIR=" + os.TempDir()}
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		t.Errorf("AgentTerm: %v", err)
	}
	if calls.Load() != 1 || f.replies.Load() != 1 || answers.Load() != 1 {
		t.Fatalf("model calls %d, accepted %d, delivered %d", calls.Load(), f.replies.Load(), answers.Load())
	}
}

// Time from the game's ask through its first poll with an answer. Forward
// the original JSON unchanged so unknown fields cannot evade board checks.
func (f *fixtureBoard) meter(t *testing.T, link *doorctx.CompanionLink, answers *atomic.Int64) *doorctx.CompanionLink {
	path := filepath.Join(t.TempDir(), "m")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var start time.Time
		var req, in, out int64
		forward := func(conn net.Conn) {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			var raw json.RawMessage
			var q doorctx.CompanionRequest
			if json.NewDecoder(io.LimitReader(conn, 16384)).Decode(&raw) != nil ||
				json.Unmarshal(raw, &q) != nil || bytes.Contains(raw, []byte("draft-secret")) {
				t.Error("invalid game request or leaked draft")
				return
			}
			if q.Op == "ask" {
				start = time.Now()
				req, in, out = f.requests.Load(), f.inBytes.Load(), f.outBytes.Load()
			}
			b, err := net.DialTimeout("unix", link.Socket, time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			defer b.Close()
			b.SetDeadline(time.Now().Add(3 * time.Second))
			var r doorctx.CompanionResponse
			if json.NewEncoder(b).Encode(raw) != nil ||
				json.NewDecoder(b).Decode(&r) != nil || json.NewEncoder(conn).Encode(r) != nil {
				t.Error("bridge exchange failed")
				return
			}
			if q.Op == "poll" && r.Answer != "" {
				if r.Answer != "Try the gate." {
					t.Error("unexpected answer")
				}
				if answers.Add(1) == 1 {
					t.Logf("ask to delivery %s, %d MCP requests, %d bytes up / %d down",
						time.Since(start).Round(time.Millisecond), f.requests.Load()-req, f.inBytes.Load()-in, f.outBytes.Load()-out)
				}
			}
		}
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			forward(conn)
		}
	}()
	t.Cleanup(func() { l.Close(); <-done })
	return &doorctx.CompanionLink{Socket: path, Token: link.Token}
}
