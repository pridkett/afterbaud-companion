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
	"sync/atomic"
	"testing"
)

func TestBREYear(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)
	var mu sync.Mutex
	var replay []byte
	var balances, purchases, replays, news, closes int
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
			if strings.HasSuffix(name, "get_realm_balances") {
				balances++
				if string(args) != "{}" {
					t.Error("unexpected balance arguments")
				}
			}
			if strings.HasSuffix(name, "open_console") && (!in.Existing || !in.New) {
				t.Error("unguarded entry")
			}
			if strings.HasSuffix(name, "close_console") && f.Done {
				closes++
			}
			if strings.HasSuffix(name, "console_input") {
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
	seedRealm(t, f)
	dir := f.game.Directory
	f.playWithModel(t, "ansi", `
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
type how much money do I have?
keys enter
wait You have 100000 GM on hand and 0 GM in the bank.
keys enter
wait Ask companion
expect Play Game
keys 0
wait Turns completed
keys enter
wait-exit
`, "You have 100000 GM on hand and 0 GM in the bank.", 2, func(w http.ResponseWriter, r *http.Request, round int64) {
		raw, _ := io.ReadAll(r.Body)
		var chat struct {
			Messages []struct {
				Role, Content string
				CallID        string `json:"tool_call_id"`
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if json.Unmarshal(raw, &chat) != nil || len(chat.Messages) < 2 || !strings.Contains(chat.Messages[0].Content, "Barren Realms Elite") {
			t.Error("missing BRE role or incorrect question")
			return
		}
		var scene struct {
			Question, Panel string
			Objects         []struct{ Name, Action string }
		}
		if json.Unmarshal([]byte(chat.Messages[1].Content), &scene) != nil || scene.Question != "how much money do I have?" || scene.Panel != "Realm menu" || len(scene.Objects) != 5 || scene.Objects[0].Name != "gold" || scene.Objects[0].Action != "100000" {
			t.Error("missing current realm counters")
		}
		for _, secret := range []string{f.token, "Example", "Private news marker", "draft-secret", "open_console", "read_messages", "start_realm_turn"} {
			if bytes.Contains(raw, []byte(secret)) {
				t.Error("unsafe model input")
			}
		}
		if round == 1 {
			if len(chat.Tools) != 3 || chat.Tools[0].Function.Name != "get_realm_balances" || bytes.Contains(raw, []byte("gold_on_hand")) {
				t.Error("missing tools or prefetched data")
			}
			fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"type":"function","id":"funds","function":{"name":"get_realm_balances","arguments":"{}"}}]}}]}`)
			return
		}
		last := chat.Messages[len(chat.Messages)-1]
		if len(chat.Messages) != 4 || last.Role != "tool" || last.CallID != "funds" || last.Content != `{"bank":0,"gold_on_hand":100000,"total":100000}` {
			t.Errorf("missing balance result: %v", last)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"You have 100000 GM on hand and 0 GM in the bank."}}]}`)
	}, "--dir", dir, "--ansi=yes")
	printed, err := f.companion(t, "", "skill", "--headless").CombinedOutput()
	if err != nil || !bytes.Contains(printed, []byte("Barren Realms Elite")) || !bytes.Contains(printed, []byte("get_realm_balances")) || bytes.Contains(printed, []byte("100000")) || bytes.Contains(printed, []byte(f.token)) {
		t.Errorf("skill inspection failed or returned private state: %v", err)
	}
	mu.Lock()
	if balances != 1 {
		t.Errorf("got %d balance reads, want one", balances)
	}
	mu.Unlock()
	run := func(fail bool, opts ...string) string {
		t.Helper()
		args := append([]string{"play", "--headless", "-character", "Example", "-deterministic", "-turns", "1"}, opts...)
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
	if purchases != 1 || replays != 1 || news != 2 || closes != 3 || f.reports.Load() != 1 {
		t.Errorf("purchases %d replays %d news %d closes %d reports %d", purchases, replays, news, closes, f.reports.Load())
	}
	mu.Unlock()
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("orphaned world lock")
	}
	out, err := f.companion(t, "", "play", "BRE", "--buy-region=false").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("turns left 0")) || !bytes.Contains(out, []byte("checkout verified")) || f.reports.Load() != 2 {
		t.Fatalf("daily play: %v %s", err, out)
	}
	out, err = f.companion(t, "", "play", "--all").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("turns left 0")) || f.reports.Load() != 3 {
		t.Fatalf("exhausted day: %v %s", err, out)
	}
}

func seedRealm(t *testing.T, f *fixtureBoard) {
	t.Helper()
	seedRealmAt(t, f, f.game.Directory)
}

func seedRealmAt(t *testing.T, f *fixtureBoard, dir string) {
	t.Helper()
	seed := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("FIXTURE_BIN"), "seed"), "-test.run=^TestPrepareBREWorld$")
	seed.Env = append(os.Environ(), "BRE_FIXTURE_WORLD="+dir, fmt.Sprintf("BRE_FIXTURE_ACCOUNT=%s:%d", f.boardID, f.player))
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

func TestBREYearDailyStyle(t *testing.T) {
	f := newFixture(t, "bre-native")
	seedRealm(t, f)
	f.setup(t)
	save := f.companion(t, "", "notebook", "persona", "--character", "Example", "--from", "-")
	save.Stdin = strings.NewReader("priority = 'security'\nhabit = 'reserve'\nvoice = 'Count the grain twice.'\n[dials]\nrisk=2\n")
	before, err := save.CombinedOutput()
	if err != nil || !bytes.Contains(before, []byte("grain council")) {
		t.Fatalf("save persona: %v %s", err, before)
	}
	out, err := f.companion(t, "", "play", "BRE", "--style", "bold", "--turns", "1", "--file=false").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("Bought one agricultural region")) || !bytes.Contains(out, []byte("turns left 7")) || f.reports.Load() != 0 {
		t.Fatalf("bounded play: %v %s", err, out)
	}
	// Save a model through the same setup command as an interactive player.
	var calls atomic.Int32
	planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		var request struct {
			Model    string
			Messages []struct{ Content string }
		}
		if json.Unmarshal(data, &request) != nil || request.Model != "ruler-model" || r.Header.Get("Authorization") != "Bearer planner-key" || r.URL.Path != "/v1/chat/completions" || len(request.Messages) != 2 {
			t.Error("wrong setup model, API or credential")
			return
		}
		prompt := request.Messages[1].Content
		if !strings.Contains(prompt, "Count the grain twice.") || !strings.Contains(prompt, "Priority security") || !strings.Contains(prompt, "game_guide") || !strings.Contains(prompt, "buy one agricultural region") || strings.Contains(prompt, f.token) || strings.Contains(prompt, "Example") {
			t.Error("missing persona, guide or options, or included private identity")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"1"}}]}`)
	}))
	defer planner.Close()
	setup := f.companion(t, "", "init", "--profile", "default")
	setup.Stdin = strings.NewReader("4\n" + planner.URL + "\n1\nruler-model\nplanner-key\n")
	if _, err := setup.CombinedOutput(); err != nil || calls.Load() != 0 {
		t.Fatalf("setup failed or contacted the model: %v", err)
	}
	out, err = f.companion(t, "", "play", "BRE").CombinedOutput()
	if calls.Load() != 7 || !bytes.Contains(out, []byte("No purchase.")) {
		t.Fatalf("expected seven model decisions to save gold, got %d: %s", calls.Load(), out)
	}
	if err != nil || !bytes.Contains(out, []byte("Priority security")) || !bytes.Contains(out, []byte("7 completed objectives")) || !bytes.Contains(out, []byte("checkout verified")) || f.reports.Load() != 1 {
		t.Fatalf("default daily play: %v %s", err, out)
	}
	after, err := f.companion(t, "", "notebook", "persona", "--character", "Example").CombinedOutput()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("daily play or temporary style changed the character profile")
	}
}

// The second realm must keep playing after the batch crosses 32 requests.
func TestBREYearAllTurns(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		calls int32
		want  []string
	}{
		{"all", nil, 36, []string{"18 completed objectives", "18 completed objectives"}},
		{"explicit cap", []string{"--calls", "10"}, 10, []string{"8 completed objectives", "2 completed objectives", "Planning limit reached."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.args == nil {
				t.Setenv("BRE_FIXTURE_LONG_DAY", "1")
			}
			f := newFixtureGames(t, []string{"bre-native", "second-realm"}, nil)
			for _, game := range f.games {
				seedRealmAt(t, f, game.Directory)
			}
			f.setup(t, "second-realm")
			var calls atomic.Int32
			planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				fmt.Fprint(w, `{"choices":[{"message":{"content":"1"}}]}`)
			}))
			defer planner.Close()
			args := append([]string{"play", "--all"}, tc.args...)
			out, err := f.companion(t, planner.URL, args...).CombinedOutput()
			if err != nil || calls.Load() != tc.calls || bytes.Count(out, []byte("checkout verified")) != 2 || f.reports.Load() != 2 {
				t.Fatalf("daily play: %v, %d calls, %d reports: %s", err, calls.Load(), f.reports.Load(), strings.ReplaceAll(string(out), f.token, "[redacted]"))
			}
			remaining := string(out)
			for _, want := range tc.want {
				var found bool
				if _, remaining, found = strings.Cut(remaining, want); !found {
					t.Fatalf("missing %q in %s", want, strings.ReplaceAll(string(out), f.token, "[redacted]"))
				}
			}
		})
	}
}
