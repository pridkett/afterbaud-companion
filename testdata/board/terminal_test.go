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
		f.startWorld(t, "bg.sock", "--at", "1056,2144", "--no-opening", "--agent-assist", "--agent-play", "--observe-socket", "assist.sock")
		f.play(t, "kitty", exScript, "play", "--world", "bg.sock")
	})
}

func (f *fixtureBoard) startWorld(t *testing.T, socket string, opts ...string) {
	t.Helper()
	args := []string{"world", "--socket", socket, "--agent-board", f.boardID, "--agent-world", f.game.ID}
	world := exec.Command(f.game.Command[0], append(args, opts...)...)
	world.Dir, world.Env = f.game.Directory, f.game.Env
	startProcess(t, world)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(filepath.Join(world.Dir, socket)); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("world not ready")
}

func (f *fixtureBoard) play(t *testing.T, profile, script string, gameArgs ...string) {
	t.Helper()
	read := map[string]string{"thepit": "get_gladiator_status", "usurper-go": "get_adventurer_status", "exultimate": "get_avatar_status"}[f.game.ID]
	f.playWithModel(t, profile, script, "Try the gate.", 2, func(w http.ResponseWriter, r *http.Request, round int64) {
		if round == 1 {
			checkModelRequest(t, r, f.token, f.game.ID)
			fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"status","type":"function","function":{"name":%q,"arguments":"{}"}}]}}]}`, read)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var chat struct {
			Messages []struct {
				Role, Content string
				ID            string `json:"tool_call_id"`
			}
		}
		if json.Unmarshal(raw, &chat) != nil || len(chat.Messages) != 4 || bytes.Contains(raw, []byte(f.token)) || bytes.Contains(raw, []byte("draft-secret")) {
			t.Error("invalid tool round")
			return
		}
		last := chat.Messages[3]
		var data map[string]any
		field := "hp"
		if f.game.ID == "exultimate" {
			field = "stats"
		}
		if last.Role != "tool" || last.ID != "status" || json.Unmarshal([]byte(last.Content), &data) != nil || data[field] == nil {
			t.Errorf("missing %s result", read)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Try the gate."}}]}`)
	}, gameArgs...)
}

func (f *fixtureBoard) playWithModel(t *testing.T, profile, script, answer string, wantCalls int64, respond func(http.ResponseWriter, *http.Request, int64), gameArgs ...string) {
	t.Helper()
	f.setup(t)
	var calls, answers atomic.Int64
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, calls.Add(1))
	}))
	t.Cleanup(model.Close)
	f.startHelper(t, "North", model.URL)
	var asked time.Time
	var req, in, out int64
	f.observe = func(link *doorctx.CompanionLink) *doorctx.CompanionLink {
		return f.meter(t, link, func(start time.Time, q doorctx.CompanionRequest, r doorctx.CompanionResponse) {
			if q.Op == "ask" {
				asked = start
				req, in, out = f.requests.Load(), f.inBytes.Load(), f.outBytes.Load()
			}
			if q.Op != "poll" || r.Answer == "" {
				return
			}
			if r.Answer != answer {
				t.Error("unexpected answer")
			}
			if answers.Add(1) == 1 {
				t.Logf("ask to delivery %s, %d MCP requests, %d bytes up / %d down",
					time.Since(asked).Round(time.Millisecond), f.requests.Load()-req, f.inBytes.Load()-in, f.outBytes.Load()-out)
			}
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	cmd := f.terminal(t, ctx, profile, gameArgs...)
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		t.Errorf("AgentTerm: %v", err)
	}
	if calls.Load() != wantCalls || f.replies.Load() != 1 || answers.Load() != 1 {
		t.Fatalf("model calls %d, accepted %d, delivered %d", calls.Load(), f.replies.Load(), answers.Load())
	}
}

func (f *fixtureBoard) terminal(t *testing.T, ctx context.Context, profile string, gameArgs ...string) *exec.Cmd {
	t.Helper()
	out := t.TempDir()
	args := []string{"run", "--profile", profile, "--dir", f.game.Directory, "--out", out,
		"--env", "RENEGADE_CONTEXT=" + f.launch(t, profile == "kitty")}
	if f.game.ID == "exultimate" {
		args = append(args, "--cols", "100", "--rows", "30", "--cell", "10x20")
	}
	for _, v := range f.game.Env {
		args = append(args, "--env", v)
	}
	args = append(args, "--", f.game.Command[0])
	cmd := exec.CommandContext(ctx, "agentterm", append(args, gameArgs...)...)
	cmd.Env = []string{"HOME=" + out, "XDG_CONFIG_HOME=" + out, "TMPDIR=" + os.TempDir()}
	return cmd
}

// Timestamp requests at the private launch socket. Forward
// the original JSON unchanged so unknown fields cannot evade board checks.
func (f *fixtureBoard) meter(t *testing.T, link *doorctx.CompanionLink, report func(time.Time, doorctx.CompanionRequest, doorctx.CompanionResponse)) *doorctx.CompanionLink {
	path := filepath.Join(t.TempDir(), "m")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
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
			start := time.Now()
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
			report(start, q, r)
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
