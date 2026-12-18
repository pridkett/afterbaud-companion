package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

// Each seed supplies the board's visible panels, independent of the keys
// sent by the adapter. Check every dispatched key and its expected prompt.
type fixture struct {
	t                     *testing.T
	panels                []pitView
	keys                  string
	seat, create, blocked bool
	reports               []report.Checkout
}

func (*fixture) Identity() (string, string)                               { return "board", "acct" }
func (*fixture) RefreshGrant(context.Context, string) (bool, bool, error) { return true, true, nil }
func (b *fixture) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Console: b.seat}, nil
}
func (*fixture) CheckIn(context.Context, string) (link.History, error) {
	return link.History{Day: "2026-12-17"}, nil
}
func (*fixture) BoardDay(context.Context, string) (string, error) { return "2026-12-17", nil }
func (b *fixture) Activity(context.Context, string, string) (link.Activity, error) {
	return link.Activity{Day: "2026-12-17", Played: !b.blocked}, nil
}
func (b *fixture) ReportGame(_ context.Context, c report.Checkout) (bool, error) {
	if b.seat {
		b.t.Fatal("reported before closing")
	}
	b.reports = append(b.reports, c)
	return true, nil
}
func (*fixture) GameSchema(game, tool string) json.RawMessage {
	if tool != "open_console" && tool != "close_console" && tool != "console_input" {
		family := map[string]string{"thepit": "thepit", "lord-native": "lord", "usurper-go": "usurper", "sre": "sre", "bre-native": "bre-native"}[game]
		pair := signatures[family]
		if tool != pair[0] && tool != pair[1] {
			return nil
		}
		return json.RawMessage(`{"type":"object","properties":{"session":{"type":"string"},"step":{"type":"integer"},"compact":{"type":"boolean"}},"required":["session","step"]}`)
	}

	return json.RawMessage(`{"type":"object","properties":{"new_only":{"type":"boolean"},"existing_only":{"type":"boolean"},"session":{"type":"string"},"expect_prompt":{"type":"string"},"step":{"type":"integer"},"keys":{"type":"string"}}}`)
}

func (b *fixture) ConsoleCall(_ context.Context, game, tool string, raw json.RawMessage, out any) error {
	var args struct {
		New      bool `json:"new_only"`
		Existing bool `json:"existing_only"`
		Step     int
		Keys     string
		Prompt   string `json:"expect_prompt"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		b.t.Fatal(err)
	}
	f := console.Frame{Session: "private", Step: args.Step}
	switch tool {
	case "open_console":
		if !args.New || args.Existing == b.create {
			b.t.Fatal("unsafe entry")
		}
		if b.blocked {
			f.Done = true
			f.Reason = "unavailable"
		}
	case "console_input":
		if args.Step != len(b.keys)+1 || args.Prompt != b.panels[len(b.keys)].Menu || len(args.Keys) != 1 {
			b.t.Fatal("unguarded key")
		}
		b.keys += args.Keys
	case "close_console":
		f.Done = true
	default:
		b.t.Fatal("unexpected tool")
	}
	if !f.Done {
		if args.Step >= len(b.panels) {
			b.t.Fatalf("extra action after %s", b.keys)
		}
		v := b.panels[args.Step]
		f.Prompt = v.Menu
		f.Ready = true
		f.Text = "private transcript"
		f.State, _ = json.Marshal(v)
	}
	b.seat = !f.Done
	*out.(*console.Frame) = f
	return nil
}

func seed(t *testing.T) (*fixture, profile.Profile, Options) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://board.invalid/mcp", BoardID: "board", AccountID: "acct", KeyRef: "env:BOARD_TOKEN", Games: []string{"thepit"}}
	o := Options{Game: "thepit", Character: "Traveller", Turns: 12, RetreatHP: 5, Duration: time.Minute, Heal: true, File: true, Deterministic: true}
	b := &fixture{t: t, panels: []pitView{panel("town", 10, 20, 8), panel("arena", 10, 20, 8), panel("combat", 10, 20, 8)}}
	return b, p, o
}

func panel(menu string, hp, gold, bank int) pitView {
	v := pitView{Duel: new(bool), Alias: "Traveller", HP: hp, MaxHP: 10, Level: 1, Gold: gold, Bank: bank, Menu: menu, Equipment: []string{"Hands", "None", "Loin Cloth"}}
	switch menu {
	case "town":
		v.Choices = []string{"[A] Arena     [W] Weapons", "[M] Magic     [*] Healer", "[+] Deposit   [-] Withdraw", "[C] Challenge [L] Log"}
	case "arena":
		v.Choices = []string{"[A] Trainees    [G] Dragons", "[Q] Back"}
	case "combat":
		v.Choices = []string{"[A] Advance / strike  [F] Fire", "[U] Use magic   [5] Wait", "[1-9] Move      [Q] Retreat"}
		v.Fight = &pitFight{Foe: "Robber", Round: 1, HP: 5, MaxHP: 5, Monster: 1, Level: 1}
	case "healer":
		v.Choices = []string{fmt.Sprintf("[H] Heal all   %d gp", v.price()), "[R] Recover from defeat free", "[Q] Back"}
	case "deposit":
		v.Choices = []string{"[A] All   [1] 10 gp   [2] 100 gp", "[Q] Back"}
	}
	return v
}

func TestPractice(t *testing.T) {
	for _, s := range []struct {
		name, notice          string
		hp, gold              int
		heal, revive, retreat bool
		wantKeys, summary     string
		wantHP, wantBank      int
	}{
		{"victory", "Victory over Robber! +10 gp", 8, 30, true, false, false, "AAA*HQ+AQ", "Victory", 10, 34},
		{"no spending", "Victory over Robber! +10 gp", 8, 30, false, false, false, "AAA+AQ", "Paid healing disabled", 8, 38},
		{"defeat", "Defeated! Visit the healer [*].", 0, 10, true, true, false, "AAA*RHQ", "Defeat", 10, 8},
		{"short funds", "Defeated! Visit the healer [*].", 0, 4, true, true, false, "AAA*RQ+AQ", "Insufficient gold", 5, 12},
		{"retreat", "You concede the fight. One loss recorded.", 5, 20, true, false, true, "AAAQ*HQ+AQ", "one loss", 10, 18},
	} {
		t.Run(s.name, func(t *testing.T) {
			b, p, o := seed(t)
			if s.name == "short funds" {
				for i := range b.panels {
					b.panels[i].Gold = 8
				}
			}
			b.create = s.name == "victory"
			o.Create, o.Heal = b.create, s.heal
			if s.retreat {
				v := panel("combat", 5, 20, 8)
				v.Fight.Round = 2
				b.panels = append(b.panels, v)
			}
			v := panel("town", s.hp, s.gold, 8)
			v.Notice = s.notice
			b.panels = append(b.panels, v)
			if s.heal {
				b.panels = append(b.panels, panel("healer", s.hp, s.gold, 8))
				if s.revive {
					b.panels = append(b.panels, panel("healer", 5, s.gold, 8))
				}
				if s.wantHP == 10 {
					b.panels = append(b.panels, panel("healer", 10, s.wantBank-8, 8))
				}
				b.panels = append(b.panels, panel("town", s.wantHP, s.wantBank-8, 8))
			}
			if s.wantBank > 8 {
				b.panels = append(b.panels, panel("deposit", s.wantHP, s.wantBank-8, 8), panel("deposit", s.wantHP, 0, s.wantBank), panel("town", s.wantHP, 0, s.wantBank))
			}
			r, err := Play(t.Context(), b, p, o, nil)
			t.Log(r)
			if err != nil || r.Status != "finished" || !strings.Contains(r.Recap, s.summary) || b.keys != s.wantKeys || b.seat || !r.Console.Closed || r.Console.Pending || r.Calls != 0 || r.Report != "checkout verified" {
				t.Fatal(err, b.keys)
			}
			if len(b.reports) != 1 || b.reports[0].Status != "finished" || b.reports[0].Turns != nil || b.reports[0].Feedback != "" || strings.Contains(b.reports[0].Summary, "gold") {
				t.Fatal(b.reports)
			}
			book, err := notebook.Open(p, o.Game, o.Character)
			if err != nil {
				t.Fatal(err)
			}
			n, err := book.Read()
			if err != nil || !strings.Contains(n.State, fmt.Sprintf("HP %d/10, 0 gold, bank %d, panel town", s.wantHP, s.wantBank)) || !strings.Contains(n.Recaps, s.summary) || !strings.Contains(n.Confirmed, "choices") || n.Goals == "" {
				t.Fatal("missing checkpoint", err)
			}
		})
	}
}

func TestStopBeforeUnsafeInput(t *testing.T) {
	for _, s := range []struct {
		name, want string
		change     func(*fixture)
	}{
		{"blocked", "", func(b *fixture) { b.blocked = true }},
		{"wrong name", "", func(b *fixture) { b.panels[0].Alias = "Elsewhere" }},
		{"low health", "", func(b *fixture) { b.panels[0].HP = 5 }},
		{"group level", "", func(b *fixture) { b.panels[0].Level = 3 }},
		{"saved fight", "", func(b *fixture) { b.panels[0] = b.panels[2] }},
		{"wrong roster", "A", func(b *fixture) { b.panels[1].Choices = []string{"[A] TraineesPlus"} }},
		{"duel", "AA", func(b *fixture) { *b.panels[2].Duel = true }},
		{"ambush", "AA", func(b *fixture) { b.panels[2].Fight.Monster = 23 }},
		{"stale", "AA", func(b *fixture) { b.panels[2].Notice = "State changed. Review before acting." }},
		{"extra enemy", "AA", func(b *fixture) { b.panels[2].Fight.Others = []json.RawMessage{json.RawMessage("{}")} }},
	} {
		t.Run(s.name, func(t *testing.T) {
			b, p, o := seed(t)
			s.change(b)
			o.File = b.blocked
			r, err := Play(t.Context(), b, p, o, nil)
			t.Log(r)
			if err == nil || r.Status == "finished" || !r.Console.Closed || b.seat || b.keys != s.want {
				t.Fatal(err, b.keys)
			}
			v, mode, err := report.Load(p, r.ID)
			if err != nil || v.Status != r.Status {
				t.Fatal(err)
			}
			if b.blocked {
				if len(b.reports) != 1 || b.reports[0].Status != "blocked" || b.reports[0].Feedback == "" {
					t.Fatal("missing feedback")
				}
			} else if len(b.reports) != 0 || mode != report.Preview {
				t.Fatal("filed without approval")
			}
		})
	}
}

func TestPlanningBudget(t *testing.T) {
	for _, s := range []struct{ name, reply, keys string }{{"spend", "1", "AA5"}, {"invalid", "C", "AA"}} {
		t.Run(s.name, func(t *testing.T) {
			b, p, o := seed(t)
			o.Deterministic, o.Calls, o.CallMicros, o.SpendMicros = false, 3, 2, 2
			v := panel("combat", 9, 20, 8)
			v.Fight.Round = 2
			b.panels = append(b.panels, v)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				text := string(raw)
				if strings.Contains(text, "Traveller") || strings.Contains(text, "private transcript") || !strings.Contains(text, "wait one round") {
					t.Error("bad model projection")
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, s.reply)
			}))
			defer srv.Close()
			router, err := model.New(model.Config{Profiles: map[string]model.Profile{"local": {Endpoint: srv.URL, Model: "fixture", Timeout: "5s", ContextBytes: 4096, MaxTokens: 10, CallBudget: 3}}, Tasks: map[model.Task]string{model.Planning: "local"}})
			if err != nil {
				t.Fatal(err)
			}
			r, err := Play(t.Context(), b, p, o, router)
			t.Log(r)
			if err == nil || b.keys != s.keys || r.Calls != 1 || router.Remaining(model.Planning) != 2 || r.Status != "paused" || !r.Console.Closed {
				t.Fatal(err, b.keys)
			}
		})
	}
}

func TestResume(t *testing.T) {
	for _, test := range []string{"saved trainee", "saved duel", "town", "turn limit"} {
		t.Run(test, func(t *testing.T) {
			b, p, o := seed(t)
			o.Resume = true
			o.Create = true
			if o.Validate() == nil {
				t.Fatal("resume must forbid registration")
			}
			o.Create = false
			v := b.panels[2]
			v.Fight.Round = 7
			b.panels = []pitView{v}
			switch test {
			case "saved trainee":
				b.panels[0].Gold = 0
				end := panel("town", 10, 0, 8)
				end.Notice = "Victory over Robber!"
				b.panels = append(b.panels, end)
			case "saved duel":
				*v.Duel = true
			case "town":
				b.panels[0] = panel("town", 10, 0, 8)
			case "turn limit":
				o.Turns = 1
				next := panel("combat", 9, 20, 8)
				next.Fight.Round = 8
				b.panels = append(b.panels, next)
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if b.seat || !r.Console.Closed || (err == nil) != (test == "saved trainee") {
				t.Fatal(r, err)
			}
			if test == "saved trainee" || test == "turn limit" {
				if b.keys != "A" {
					t.Fatal(b.keys)
				}
			} else if b.keys != "" {
				t.Fatal(b.keys)
			}
		})
	}
}
