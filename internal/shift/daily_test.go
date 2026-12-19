package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/report"
)

func (*fixture) Skill(context.Context, string) (model.Skill, error) {
	return model.Skill{Title: "Worker", Instructions: "Always check the stamina gauge.", Tools: []model.HintTool{
		{Name: "get_gladiator_status", Read: func(context.Context) (any, error) {
			return json.RawMessage(`{"hp":10,"mail":"private transcript","secret":34,"level":null}`), nil
		}},
		{Name: "get_mail", Read: func(context.Context) (any, error) { panic("unexpected read") }},
	}}, nil
}

func TestDailyStyle(t *testing.T) {
	// All styles face identical balances, prices and combat odds.
	buy := model.Turn{Options: []string{"buy one agricultural region", "save gold"}, Stats: map[string]int{"gold": 4500, "price": 1200, "agricultural": 2, "regions": 15, "food": 300}}
	fight := model.Turn{Options: []string{"attack", "run"}, Stats: map[string]int{"hp": 8, "max_hp": 20, "foe_hp": 10}}
	for _, tc := range []struct {
		style      string
		buy, fight int
	}{{"bold", 0, 0}, {"cautious", 1, 1}, {"merchant", 0, 0}} {
		d := dailyPlay{style: tc.style}
		d.prepare(notebook.Character{})
		if d.pick(buy) != buy.Options[tc.buy] || d.pick(fight) != fight.Options[tc.fight] {
			t.Fatal(tc.style, d.pick(buy), d.pick(fight))
		}
	}
	d := dailyPlay{style: "persona"}
	d.prepare(notebook.Character{Dials: map[string]int{"risk": 2, "greed": 1, "aggression": 1}})
	if d.pick(buy) != buy.Options[1] {
		t.Fatal("ignored risk")
	}
	d.prepare(notebook.Character{Dials: map[string]int{"risk": 10, "greed": 1, "aggression": 9}})
	if d.pick(buy) != buy.Options[0] {
		t.Fatal("ignored changed dial")
	}
}

func TestDailySkillAndPrivacy(t *testing.T) {
	for _, tc := range []struct {
		style, expected string
		share           bool
	}{{"bold", "bold", false}, {"persona", "Priority security", false}, {"persona", "Priority security", true}} {
		t.Run(fmt.Sprintf("%s/share=%t", tc.style, tc.share), func(t *testing.T) {
			checkDailyPlanner(t, tc.style, tc.expected, tc.share)
		})
	}
}

func checkDailyPlanner(t *testing.T, style, expected string, share bool) {
	t.Helper()
	b, p, o := seed(t)
	o.Heal, o.Deterministic, o.Calls = false, false, 1
	o.OmitPersona = !share
	book, err := notebook.Open(p, o.Game, o.Character)
	if err != nil {
		t.Fatal(err)
	}
	if err := book.ApplyProfile(strings.NewReader(`background="A former falconer"
strategy="Press only a clear advantage"
priority="security"
habit="reserve"`), "PRIVATE-REASON"); err != nil {
		t.Fatal(err)
	}
	if err := book.Record(notebook.Update{State: "PRIVATE-STATE", Issue: "PRIVATE-ISSUE"}); err != nil {
		t.Fatal(err)
	}
	o.Character = ""
	victory := panel("town", 8, 30, 8)
	victory.Notice = "Victory over Robber! +10 gp"
	b.panels = append(b.panels, victory, panel("deposit", 8, 30, 8), panel("deposit", 8, 0, 38), panel("town", 8, 0, 38))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		text := string(data)
		if !strings.Contains(text, "saved_hp") || strings.Contains(text, "saved_secret") || !strings.Contains(text, "stamina gauge") || !strings.Contains(text, expected) || strings.Contains(text, "Traveller") || strings.Contains(text, "private transcript") {
			t.Error("unscoped model input or missing guide and style")
		}
		if strings.Contains(text, "falconer") != share || strings.Contains(text, "Press only") != share || strings.Contains(text, "PRIVATE-") {
			t.Error("wrong persona context")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"0"}}]}`)
	}))
	defer srv.Close()
	router, err := model.New(model.Config{Profiles: map[string]model.Profile{"local": {Endpoint: srv.URL, Model: "fixture", Timeout: "5s", ContextBytes: 8192, MaxTokens: 10, CallBudget: 1}}, Tasks: map[model.Task]string{model.Planning: "local"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Playtest(t.Context(), b, p, o, style, router)
	if err != nil || r.Calls != 1 || !r.Console.Closed || b.keys != "AAA+AQ" || len(b.reports) != 1 {
		t.Fatal(r, err, b.keys, b.reports)
	}
	raw, _ := json.Marshal(b.reports)
	for _, s := range []string{"Traveller", "stamina", "gold", "bold", "HP", "private", "security", "PRIVATE-", "falconer", "Press only"} {
		if strings.Contains(string(raw), s) {
			t.Fatal("private report content", s)
		}
	}
	n, err := book.Read()
	if err != nil || len(n.Dials) != 5 || !strings.Contains(n.Recaps, "Victory") {
		t.Fatal("missing character notes")
	}
}

func TestDailySRE(t *testing.T) {
	b, p, o := solarSeed(t)
	o.FoodPlanetCredits = 0
	v := b.views[1]
	v.Progress, v.Phase, v.Turns = new(false), new(0), new(1)
	end := v
	end.Turns = new(0)
	b.prompts = []string{"system_menu", "galaxy_menu", "food_market", "government_spending", "attack_message", "deposit", "galaxy_menu"}
	b.views = []sreView{b.views[0], v, {}, b.views[2], {}, {}, end}
	r, err := Playtest(t.Context(), b, p, o, "cautious", nil)
	if err != nil || !slices.Equal(b.inputs, []string{"2", "4", "C", "\n", "N", "Y"}) || r.Status != "finished" || len(b.reports) != 1 || *b.reports[0].Turns != 0 {
		t.Fatal(b.inputs, r, err)
	}
}

func TestDailyStops(t *testing.T) {
	b, p, o := seed(t)
	o.Heal = false
	o.Game = "unsupported"
	p.Games = []string{o.Game}
	r, err := Playtest(t.Context(), b, p, o, "persona", nil)
	if err == nil || r.Status != "blocked" || len(b.reports) != 1 || !strings.Contains(b.reports[0].Summary, "No compatible") || b.keys != "" {
		t.Fatal(err, r, b.reports)
	}
	if _, err := (report.Visit{Game: o.Game, Status: "blocked", Stop: "private"}).Build(1); err == nil {
		t.Fatal("accepted arbitrary stop reason")
	}
}

func TestDailySREUnknownPrompt(t *testing.T) {
	c := colonization{session: &session{opts: Options{daily: &dailyPlay{}}}}
	f := console.Frame{Prompt: "input_step_4", Step: 4, Text: "Do you wish to visit the bank?  [y/N]"}
	if c.dailyTurn(t.Context(), f).Keys != "" {
		t.Fatal("trusted unscoped text")
	}
	f.Text = "Your empire requires 28,870 credits this year.  You have 1,121,385 credits.\r\n" + f.Text
	if c.dailyTurn(t.Context(), f).Keys != "N" {
		t.Fatal("missed expense prompt")
	}
}

func TestDailyStructuredGames(t *testing.T) {
	t.Run("trade survey", func(t *testing.T) {
		base, p, o := seed(t)
		o.Game, o.Character, o.Heal = "tradewars-go", "", false
		p.Games = []string{o.Game}
		b := &marketBoard{fixture: base, sector: 218, scanner: true, cash: 300, turns: 4, cargo: []int{6, 0, 0}, survey: true}
		r, err := Playtest(t.Context(), b, p, o, "merchant", nil)
		if err != nil || b.sector != 84 || b.turns != 0 || !slices.Equal(b.actions, []string{"scan_adjacent_holographic", "autopilot"}) || len(b.reports) != 1 || !strings.Contains(b.reports[0].Summary, "Daily allowance exhausted") {
			t.Fatal(r, err, b.actions, b.reports)
		}
	})
	t.Run("captain", func(t *testing.T) {
		base, p, o := seed(t)
		o.Game, o.Character, o.Heal = planetsID, "", false
		p.Games = []string{o.Game}
		b := &planetsFixture{fixture: base, scenario: "survey"}
		r, err := Playtest(t.Context(), b, p, o, "persona", nil)
		if err != nil || b.writes != 0 || len(b.reports) != 1 || !strings.Contains(r.Recap, "5 worlds") {
			t.Fatal(r, err, b.writes, b.reports)
		}
	})
	t.Run("ruler", func(t *testing.T) {
		base, p, o := seed(t)
		o.Game, o.Character, o.Heal, o.Turns = "the-realms", "", false, 2
		p.Games = []string{o.Game}
		b := &realmsFixture{fixture: base, scenario: "daily"}
		r, err := Playtest(t.Context(), b, p, o, "persona", nil)
		if err != nil || b.moves != 1 || b.opens != 1 || b.ends != 1 || len(b.reports) != 1 || !strings.Contains(r.Recap, "Explored one hex") {
			t.Fatal(r, err, b.moves, b.reports)
		}
	})
}

func TestDailyPublicFindings(t *testing.T) {
	s := session{opts: Options{Game: "bre-native", daily: &dailyPlay{completed: 2}}, result: Result{Status: "paused", Console: console.Result{RecoveredInput: true, Problems: []string{stalledCounter}}}}
	v, err := s.visit(s.opts.daily.history)
	if err != nil || len(v.Problems) != 2 || v.Problems[1].Tool != "console_input" || v.Problems[1].Observed != "receipt after retry" {
		t.Fatal(v, err)
	}
	plan, err := v.Build(1)
	if err != nil || !strings.Contains(plan.Parts[0].Feedback, "unchanged turn counter") || !strings.Contains(plan.Parts[0].Summary, "Completed 2 objectives") {
		t.Fatal(plan, err)
	}
}

type newDayBoard struct {
	*sreBoard
	checks int
}

func (b *newDayBoard) BoardDay(context.Context, string) (string, error) {
	b.checks++
	if b.checks > 1 {
		return "2026-12-18", nil
	}
	return "2026-12-17", nil
}

func TestDailyRollover(t *testing.T) {
	b, p, o := solarSeed(t)
	o.FoodPlanetCredits = 0
	start := b.views[1]
	start.Progress, start.Phase, start.Turns = new(false), new(0), new(2)
	end := start
	end.Turns = new(1)
	b.prompts = []string{"system_menu", "galaxy_menu", "galaxy_menu"}
	b.views = []sreView{b.views[0], start, end}
	board := &newDayBoard{sreBoard: b}
	r, err := Playtest(t.Context(), board, p, o, "persona", nil)
	if err == nil || board.checks < 2 || !strings.Contains(r.Recap, "Board day changed") || !slices.Equal(b.inputs, []string{"2", "4"}) || !r.Console.Closed {
		t.Fatal(r, err, board.checks, b.inputs)
	}
}

func TestPersonaPreferences(t *testing.T) {
	c := notebook.Character{Dials: map[string]int{"risk": 5, "greed": 5, "aggression": 5}, Priority: "growth", Habit: "none", LuckyNumber: 7}
	buy := model.Turn{Options: []string{"buy one agricultural region", "save gold"}, Stats: map[string]int{"gold": 4500, "price": 1200, "regions": 15, "agricultural": 5, "food": 300}}
	d := dailyPlay{style: "persona"}
	d.prepare(c)
	if d.pick(buy) != buy.Options[0] {
		t.Fatal("expansionist skipped affordable land")
	}
	c.Priority = "wealth"
	d.prepare(c)
	if d.pick(buy) != buy.Options[1] {
		t.Fatal("ignored wealth goal")
	}
	c.Priority, c.Habit = "growth", "reserve"
	d.prepare(c)
	if d.pick(buy) != buy.Options[1] {
		t.Fatal("spent emergency reserve")
	}
	c.Habit = "lucky"
	d.prepare(c)
	step := model.Turn{Game: "the-realms", Options: []string{"east", "west", "north", "south"}}
	if d.pick(step) != "north" {
		t.Fatal("missed lucky route")
	}
}
