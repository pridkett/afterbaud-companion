package transport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestBREYear(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)
	var mu sync.Mutex
	var replay []byte
	var purchases, replays, news, closes int
	var board *fixtureBoard
	var leave func()
	filter := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var rpc struct {
				Params struct {
					Name      string
					Arguments json.RawMessage
				}
			}
			json.Unmarshal(raw, &rpc)
			name, args := rpc.Params.Name, rpc.Params.Arguments
			var in struct {
				Prompt   string `json:"expect_prompt"`
				Keys     string
				Existing bool `json:"existing_only"`
				New      bool `json:"new_only"`
			}
			json.Unmarshal(args, &in)
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)
			var response struct {
				Result struct {
					StructuredContent struct {
						Prompt, Text string
						Done         bool
						State        struct {
							Gold    int
							Regions map[string]int
							Step    int `json:"turn_step"`
						}
					}
				}
			}
			json.Unmarshal(rec.Body.Bytes(), &response)
			f := response.Result.StructuredContent
			if strings.HasSuffix(name, "open_console") && (!in.Existing || !in.New) {
				t.Error("unguarded entry")
			}
			if strings.HasSuffix(name, "close_console") && f.Done {
				closes++
			}
			if strings.HasSuffix(name, "console_input") {
				t.Log(in.Prompt, "=>", f.Prompt)
				if in.Prompt == "realm_menu" && in.Keys == "4" && strings.Contains(f.Text, "Private news marker") {
					news++
				}
				if in.Prompt == "buy_agricultural" {
					if in.Keys != "1\n" {
						t.Error("unexpected quantity")
					}
					if replay == nil {
						purchases++
						replay = args
						panic(http.ErrAbortHandler)
					}
					if !bytes.Equal(replay, args) {
						t.Error("new purchase after lost reply")
					}
					replays++
				}
				if replays == 1 && leave == nil && f.Prompt == "spending" {
					if f.State.Regions["agricultural"] != 3 || f.State.Gold < 1000 || f.State.Step != 10 {
						t.Error("bad receipt")
					}
					// Let the player preempt the job before the next input.
					leave = board.app.FixtureTerminal(board.game.ID, board.player)
				}
			}
			if name == "afterbaud_report_game" && (bytes.Contains(args, []byte("gold")) || bytes.Contains(args, []byte("agricultural")) || bytes.Contains(args, []byte("Example"))) {
				t.Error("private details in checkout")
			}
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
		})
	}
	f := newFixtureWithFilter(t, "bre-native", filter)
	board = f
	dir := f.game.Directory
	seed := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("FIXTURE_BIN"), "seed"), "-test.run=^TestPrepareBREWorld$")
	seed.Env = append(os.Environ(), "BRE_FIXTURE_WORLD="+dir, fmt.Sprintf("BRE_FIXTURE_ACCOUNT=%s:%d", f.boardID, f.player))
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	f.play(t, "ansi", `
wait Press Any Key
keys enter
wait Ask companion
keys ?
wait Ask companion
type !1
wait Question >
type draft-secret
keys esc
wait Ask companion
type !1
wait Question >
type Where now?
keys enter
wait Try the gate.
keys enter
wait Ask companion
expect Play Game
keys 0
wait Turns completed
keys enter
wait-exit
`, "--dir", dir, "--ansi=yes")
	run := func(fail bool, opts ...string) string {
		t.Helper()
		args := append([]string{"play", "-game", "bre-native", "-character", "Example", "-deterministic", "-turns", "1"}, opts...)
		out, err := f.companion(t, "", args...).CombinedOutput()
		if (err != nil) != fail {
			t.Fatalf("unexpected exit %v %s", err, out)
		}
		if f.app.GamePresenceFor(f.game.ID, f.player).Self.Console {
			t.Fatal("orphaned seat")
		}
		return string(out)
	}
	lock := filepath.Join(dir, "INUSE.FLG")
	if err := os.WriteFile(lock, []byte("999999999\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run(true, "-buy-region"), "refused") {
		t.Fatal("busy world was not refused")
	}
	if data, err := os.ReadFile(lock); err != nil || string(data) != "999999999\n" {
		t.Fatal("other owner's lock changed")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if out := run(true, "-buy-region"); !strings.Contains(out, "paused") || !strings.Contains(out, "Bought one agricultural region") {
		t.Fatal("expected interruption")
	}
	mu.Lock()
	if leave == nil {
		mu.Unlock()
		t.Fatal("expected terminal preemption")
	}
	leave()
	mu.Unlock()
	if !strings.Contains(run(true, "-buy-region"), "unfinished year") {
		t.Fatal("failed to detect saved spending")
	}
	if out := run(false, "-resume", "-file"); !strings.Contains(out, "checkout verified") || !strings.Contains(out, "turns left 7") || !strings.Contains(out, "Years played 1") || !strings.Contains(out, "3 agricultural") {
		t.Fatal("year not finished")
	}
	mu.Lock()
	defer mu.Unlock()
	if purchases != 1 || replays != 1 || news != 2 || closes != 3 || f.reports.Load() != 1 {
		t.Fatalf("purchases %d replays %d news %d closes %d reports %d", purchases, replays, news, closes, f.reports.Load())
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("orphaned world lock")
	}
}
