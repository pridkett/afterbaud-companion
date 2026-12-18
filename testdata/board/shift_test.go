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
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type shiftTrace struct {
	sync.Mutex
	t     *testing.T
	fault string
	child chan *os.Process
	leave func()

	calls, opens, closes, steps      int
	combat, heals, deposits, replays int
	checkouts                        []string

	session string
	step    int
	replay  []byte
	state   pitBalance
}

type pitBalance struct{ Gold, Bank, HP, MaxHP, Level int }

// Observe both sides of each write. Only aggregate counts leave the fixture.
// Faults are one-shot, at exact protocol boundaries, independent of timing.
func (s *shiftTrace) filter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			s.t.Error("cannot read board request")
			return
		}
		var rpc struct {
			Params struct {
				Name      string
				Arguments json.RawMessage
			}
		}
		json.Unmarshal(raw, &rpc)
		name := rpc.Params.Name
		args := rpc.Params.Arguments
		var in struct {
			Keys, Session string
			Prompt        string `json:"expect_prompt"`
			Step          int
			NewOnly       bool `json:"new_only"`
			ExistingOnly  bool `json:"existing_only"`
		}
		json.Unmarshal(args, &in)
		stale := name == "game_thepit.console_input" && s.fault == "stale" && in.Prompt == "combat"
		if stale {
			s.fault = ""
			raw = bytes.Replace(raw, []byte(`"expect_prompt":"combat"`), []byte(`"expect_prompt":"arena"`), 1)
			r.ContentLength = int64(len(raw))
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, r)
		var resp struct {
			Result struct {
				StructuredContent struct {
					Session string
					Step    int
					State   pitBalance
					Done    bool
				}
			}
		}
		json.Unmarshal(rec.Body.Bytes(), &resp)
		frame := resp.Result.StructuredContent
		switch name {
		case "game_thepit.open_console":
			if s.session != "" || frame.Session == "" || !in.NewOnly || in.ExistingOnly != (s.opens > 0) {
				s.t.Error("unsafe console acquisition")
			}
			if s.opens == 0 && frame.State != (pitBalance{Gold: 200, HP: 10, MaxHP: 10, Level: 1}) {
				s.t.Error("unexpected starting fighter")
			}
			if s.opens > 0 && frame.State != s.state {
				s.t.Error("balance changed on relaunch")
			}
			s.opens++
			s.session, s.step, s.state = frame.Session, 0, frame.State
		case "game_thepit.console_input":
			if in.Session != s.session || frame.Session != s.session || s.session == "" {
				s.t.Error("wrong seat")
			}
			switch {
			case stale:
				if frame.Step != s.step || frame.State != s.state {
					s.t.Error("stale action advanced")
				}
			case s.replay != nil:
				if !bytes.Equal(args, s.replay) || frame.State != s.state || frame.Step != s.step {
					s.t.Error("unsafe replay")
				}
				s.replays++
				s.replay = nil
			default:
				if in.Step != s.step+1 || frame.Step != in.Step {
					s.t.Error("skipped or duplicated step")
				}
				s.charge(in.Prompt, in.Keys, args, frame.State)
				s.steps++
				s.step, s.state = frame.Step, frame.State
				if s.replay != nil {
					panic(http.ErrAbortHandler)
				}
			}
		case "game_thepit.close_console":
			if s.session == "" || in.Session != s.session || frame.Session != s.session || !frame.Done {
				s.t.Error("wrong hangup")
			}
			s.closes++
			s.session = ""
		case "afterbaud_report_game":
			var checkout struct{ Status string }
			if json.Unmarshal(args, &checkout) != nil {
				s.t.Error("invalid checkout")
			}
			s.checkouts = append(s.checkouts, checkout.Status)
			if s.session != "" {
				s.t.Error("checkout before close")
			}
			if s.fault == "crash" {
				s.fault = ""
				if err := (<-s.child).Kill(); err != nil {
					s.t.Error("cannot kill client")
				}
				return
			}
		case "afterbaud_game_presence":
			if s.fault == "disconnect" && s.calls == 1 {
				s.fault = ""
				panic(http.ErrAbortHandler)
			}
		case "", "afterbaud_get_permissions", "afterbaud_list_games", "afterbaud_get_agent_activity":
		default:
			s.t.Error("unexpected tool")
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
}

func (s *shiftTrace) charge(prompt, key string, args []byte, after pitBalance) {
	before := s.state
	switch {
	case prompt == "combat":
		s.combat++
		if before.Bank != after.Bank || after.HP == 0 && after.Gold != before.Gold/2 || after.HP > 0 && after.Gold < before.Gold {
			s.t.Error("unexpected combat charge")
		}
	case prompt == "healer" && key == "H":
		s.heals++
		if before.Gold-after.Gold != (before.MaxHP-before.HP)*2*before.Level || before.Bank != after.Bank || after.HP != before.MaxHP {
			s.t.Error("unexpected healing charge")
		}
	case prompt == "deposit" && key == "A":
		s.deposits++
		if before.Gold <= 0 || after.Gold != 0 || after.Bank != before.Bank+before.Gold {
			s.t.Error("incorrect deposit")
		}
		if s.fault == "receipt" {
			s.fault = ""
			s.replay = args
		}
	default:
		if before.Gold != after.Gold || before.Bank != after.Bank {
			s.t.Error("unaccounted balance change")
		}
	}
}

func (s *shiftTrace) planner(t *testing.T, f *fixtureBoard) string {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		data, _ := io.ReadAll(r.Body)
		var chat struct {
			Model    string
			Messages []struct{ Content string }
		}
		var turn struct {
			Game    string
			Options []string
			Stats   map[string]int
		}
		if r.Header.Get("Authorization") != "" || bytes.Contains(data, []byte(f.token)) ||
			json.Unmarshal(data, &chat) != nil || chat.Model != "fixture" || len(chat.Messages) != 2 ||
			json.Unmarshal([]byte(chat.Messages[1].Content), &turn) != nil || turn.Game != "thepit" ||
			len(turn.Options) != 2 || turn.Stats["round"] < 1 {
			t.Error("invalid planning request")
		}
		s.calls++
		if s.fault == "terminal" {
			s.fault = ""
			s.leave = f.app.FixtureTerminal("thepit", f.player)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"0"}}]}`)
	}))
	t.Cleanup(model.Close)
	path := filepath.Join(f.home, "models.json")
	settings := fmt.Sprintf(`{"profiles":{"local":{"endpoint":%q,"model":"fixture","timeout":"5s","context_bytes":8192,"max_tokens":32,"call_budget":64}},"tasks":{"planning":"local"}}`, model.URL)
	if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAutonomousShift(t *testing.T) {
	// Worker debug logs contain disposable identities. Keep the trace numeric.
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)
	for _, scenario := range []string{"normal", "receipt", "crash", "disconnect", "stale", "budget", "terminal"} {
		t.Run(scenario, func(t *testing.T) { testShift(t, scenario) })
	}
}

func testShift(t *testing.T, scenario string) {
	start := time.Now()
	s := &shiftTrace{t: t, fault: scenario, child: make(chan *os.Process, 1)}
	f := newFixtureWithFilter(t, "thepit", s.filter)
	f.setup(t)
	path := s.planner(t, f)
	run := func(fail bool, args ...string) string {
		t.Helper()
		cmd := f.companion(t, "", args...)
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if scenario == "crash" && args[0] == "play" {
			s.child <- cmd.Process
		}
		err := cmd.Wait()
		s.Lock()
		defer s.Unlock()
		if scenario == "crash" && args[0] == "play" && cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatal("checkout process did not die from SIGKILL")
		}
		if (err != nil) != fail {
			t.Fatalf("%s unexpected exit: %v", args[0], err)
		}
		if f.app.GamePresenceFor(f.game.ID, f.player).Self.Console || s.opens != s.closes || s.session != "" {
			t.Fatal("orphaned console")
		}
		return buf.String()
	}
	target := []string{"-profile", "default", "-game", "thepit", "-character", "Traveller"}
	args := append([]string{"play", "-heal", "-models", path, "-calls", "64", "-call-micros", "1"}, target...)
	play := append(args[:len(args):len(args)], "-spend-micros", "64")
	first := append(play, "-create", "-file")
	if scenario == "budget" {
		first = append(args, "-create", "-file", "-spend-micros", "1")
	}
	interrupted := scenario != "normal" && scenario != "receipt"
	out := run(interrupted, first...)
	fields := strings.Fields(out)
	if len(fields) < 2 || fields[0] != "Visit" || s.opens != 1 || s.calls == 0 {
		t.Fatal("missing visit or planning")
	}
	id := fields[1]
	expected := "finished"
	switch scenario {
	case "normal", "receipt":
		if !strings.Contains(out, "finished") || !strings.Contains(out, "checkout verified") || f.reports.Load() != 1 {
			t.Fatal("incomplete checkout")
		}
		if scenario == "receipt" && s.replays != 1 {
			t.Fatal("missing identical replay")
		}
	case "crash":
		if s.fault != "" || !strings.Contains(run(false, "outbox", "review", "-id", id), `"filed":0`) {
			t.Fatalf("no interrupted checkout fields=%d fault=%s steps=%d calls=%d reports=%d", len(fields), s.fault, s.steps, s.calls, f.reports.Load())
		}
		for _, verb := range []string{"reconcile", "retry"} {
			if !strings.Contains(run(false, "outbox", verb, "-id", id), `"filed":1`) {
				t.Fatal("missing recovered checkout")
			}
		}
		if f.reports.Load() != 1 {
			t.Fatal("duplicate checkout")
		}
	default:
		want := 0
		if scenario == "budget" {
			want = 1
		}
		if s.steps != 2+want || s.combat != want || s.calls != 1 || !strings.Contains(out, "paused") {
			t.Fatalf("unsafe stop: steps=%d combat=%d calls=%d", s.steps, s.combat, s.calls)
		}
		expected = "paused,finished"
		if scenario == "terminal" {
			expected = "finished"
			if !f.app.GamePresenceFor(f.game.ID, f.player).Self.Terminal || f.reports.Load() != 0 {
				t.Fatal("lost human seat or filed while busy")
			}
			s.leave()
		}
		if !strings.Contains(run(true, play...), "-resume") || s.steps != 2+want || s.calls != 1 {
			t.Fatal("implicit resumption")
		}
		if !strings.Contains(run(false, append(play, "-resume", "-file")...), "finished") {
			t.Fatal("failed explicit resumption")
		}
	}
	if s.deposits != 1 || s.heals > 1 || s.combat < 1 || s.state.Gold != 0 || s.state.Bank <= 0 {
		t.Fatal("unaccounted mutation")
	}
	if scenario == "normal" {
		// Authorize a second full job on the same profile. This one
		// must carry the bank balance over and forbid registration.
		calls := s.calls
		out = run(false, append(play, "-file")...)
		if !strings.Contains(out, "checkout verified") || strings.Contains(out, id) || s.opens != 2 || s.calls <= calls || s.heals > 2 || s.deposits > 2 {
			t.Fatal("failed second shift")
		}
		expected = "finished,finished"
	}
	if strings.Join(s.checkouts, ",") != expected {
		t.Fatal("unexpected checkout sequence")
	}
	if !strings.Contains(run(false, append([]string{"journal"}, target...)...), "No pending action.") {
		t.Fatal("unresolved journal")
	}
	notes := filepath.Join(f.home, "notes.md")
	run(false, append([]string{"notebook", "export", "-out", notes}, target...)...)
	doc, err := os.ReadFile(notes)
	if err != nil || !bytes.Contains(doc, []byte("## Persona")) ||
		bytes.Count(doc, []byte("Combat choices")) < 2*strings.Count(expected, "finished") ||
		!bytes.Contains(doc, []byte(fmt.Sprintf("bank %d, panel town", s.state.Bank))) {
		t.Fatal("missing durable notes")
	}
	t.Logf("elapsed=%s MCP=%d model=%d seats=%d/%d steps=%d combat=%d heals=%d deposits=%d replays=%d checkouts=%d",
		time.Since(start).Round(time.Millisecond), f.requests.Load(), s.calls, s.opens, s.closes,
		s.steps, s.combat, s.heals, s.deposits, s.replays, f.reports.Load())
}

// The executable and all its worker contracts are unchanged. Only the
// authorized installation, tool namespace and player records are renamed.
func TestAutonomousShiftRenamed(t *testing.T) {
	f := newFixtureGames(t, []string{"summit", "thepit"}, nil)
	f.setup(t, "thepit")
	out, err := f.companion(t, "", "scan").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("summit  game_summit.  read,write  advice=board solo=thepit sharing=no reporting=yes")) || f.reports.Load() != 0 {
		t.Fatalf("renamed worker discovery: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
	}
	out, err = f.companion(t, "", "play", "-game", "summit", "-character", "Traveller", "-create", "-deterministic", "-heal", "-file").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("checkout verified")) || f.reports.Load() != 1 || f.app.GamePresenceFor("summit", f.player).Self.Console {
		t.Fatalf("renamed job: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
	}
	out, err = f.companion(t, "", "play", "-game", "thepit", "-character", "Traveller", "-create", "-deterministic", "-heal").CombinedOutput()
	if err != nil {
		t.Fatalf("second world: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
	}
	out, err = f.companion(t, "", "play", "--all", "--style", "bold").CombinedOutput()
	if err != nil || bytes.Count(out, []byte("checkout verified")) != 2 || f.reports.Load() != 3 || f.app.GamePresenceFor("summit", f.player).Self.Console || f.app.GamePresenceFor("thepit", f.player).Self.Console {
		t.Fatalf("multi-game play: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
	}
}

// Run the actual queue twice with the same board day. The second process
// must keep the first visit and spend no more turns, reports or model calls.
func TestAutonomousShiftNight(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)
	for _, scenario := range []string{"normal", "terminal", "crash"} {
		t.Run(scenario, func(t *testing.T) {
			s := &shiftTrace{t: t, fault: scenario, child: make(chan *os.Process, 1)}
			f := newFixtureWithFilter(t, "thepit", s.filter)
			f.setup(t)
			plan := filepath.Join(f.home, "night.json")
			if err := os.WriteFile(plan, []byte(`[["-game","thepit","-character","Traveller","-create","-heal","-calls","64","-call-micros","1","-spend-micros","64","-file"]]`), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"night", "once", "-plan", plan, "-models", s.planner(t, f)}
			first := f.companion(t, "", args...)
			var out bytes.Buffer
			first.Stdout, first.Stderr = &out, &out
			if err := first.Start(); err != nil {
				t.Fatal(err)
			}
			s.child <- first.Process
			err := first.Wait()
			if (err == nil) != (scenario == "normal") {
				t.Fatalf("first exit %v, %s", err, strings.ReplaceAll(out.String(), f.token, "[redacted]"))
			}
			s.Lock()
			calls, steps, reports := s.calls, s.steps, f.reports.Load()
			if s.leave != nil {
				s.leave()
			}
			s.Unlock()
			again, err := f.companion(t, "", args...).CombinedOutput()
			if (err == nil) != (scenario == "normal") || !bytes.Contains(again, []byte("Visit ")) {
				t.Fatal("missing restart recap")
			}
			s.Lock()
			defer s.Unlock()
			if s.opens != 1 || s.closes != 1 || calls < 1 || steps < 1 || calls != s.calls || steps != s.steps || reports != f.reports.Load() {
				t.Fatal("unsafe restart")
			}
			if scenario == "normal" && (reports != 1 || !bytes.Contains(again, []byte("checkout verified"))) {
				t.Fatal("unverified checkout")
			}
			if scenario == "terminal" && (reports != 0 || calls != 1 || s.combat != 0) {
				t.Fatal("ignored takeover")
			}
			if scenario == "crash" && (reports != 1 || !bytes.Contains(again, []byte("interrupted"))) {
				t.Fatal("lost crash state")
			}
			t.Logf("MCP=%d seats=%d/%d steps=%d model=%d checkouts=%d", f.requests.Load(), s.opens, s.closes, steps, calls, reports)
		})
	}
}
