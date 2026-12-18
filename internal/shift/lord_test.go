package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
)

// Use the board fixture for grant, profile, journal and checkout behavior.
// LORD reports player and monster stats on distinct prompts.
type lordBoard struct {
	*fixture
	screens   []console.Frame
	closes    int
	interrupt bool
}

func (b *lordBoard) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Console: b.seat, Terminal: b.interrupt && b.seat}, nil
}

func (b *lordBoard) ConsoleCall(_ context.Context, game, tool string, raw json.RawMessage, out any) error {
	var in struct {
		Existing      bool   `json:"existing_only"`
		New           bool   `json:"new_only"`
		Prompt        string `json:"expect_prompt"`
		Step          int
		Session, Keys string
	}
	if json.Unmarshal(raw, &in) != nil || game != "lord-native" {
		b.t.Fatal("bad call")
	}
	if tool != "open_console" && (!b.seat || in.Session != "owned") {
		b.t.Fatal("foreign seat")
	}
	switch tool {
	case "open_console":
		if !in.New || in.Existing == b.create || b.seat {
			b.t.Fatal("unsafe entry")
		}
		b.seat = true
	case "console_input":
		if in.Step != len(b.keys)+1 || len(in.Keys) != 1 || in.Prompt != b.screens[in.Step-1].Prompt {
			b.t.Fatal("unguarded key")
		}
		b.keys += in.Keys
	case "close_console":
		b.seat = false
		b.closes++
		*out.(*console.Frame) = console.Frame{Session: "owned", Done: true}
		return nil
	default:
		b.t.Fatal("unexpected tool")
	}
	if in.Step >= len(b.screens) {
		b.t.Fatalf("extra key, got %q", b.keys)
	}
	f := b.screens[in.Step]
	f.Ready, f.Session, f.Step = true, "owned", in.Step
	f.Text = "Private mail. Press Y to challenge another warrior."
	*out.(*console.Frame) = f
	return nil
}

func TestLORD(t *testing.T) {
	prompt := func(p string) console.Frame { return console.Frame{Prompt: p} }
	stats := func(name string, hp int) console.Frame {
		return console.Frame{Prompt: "more", State: json.RawMessage(fmt.Sprintf(`{"name":%q,"level":1,"hp":%d,"max_hp":20,"gold":500,"forest_fights":15}`, name, hp))}
	}
	forest := func(hp, left int) console.Frame {
		return console.Frame{Prompt: "forest", State: json.RawMessage(fmt.Sprintf(`{"hp":%d,"max_hp":20,"gold":500,"gems":0,"forest_fights":%d}`, hp, left))}
	}
	fight := func(hp int, monster bool) console.Frame {
		return console.Frame{Prompt: "fight", State: json.RawMessage(fmt.Sprintf(`{"forest":%t,"hp":%d,"opponent":"Bear","opponent_hp":7,"choices":[{"choice":"attack","label":"Attack"},{"choice":"run","label":"Run"}]}`, monster, hp))}
	}
	town, more, gate := prompt("town_square"), prompt("more"), prompt("realm_gate")
	ready, woods := stats("Traveller", 20), forest(20, 15)
	for _, tc := range []struct {
		name     string
		frames   []console.Frame
		keys     string
		finished bool
	}{
		{"inn and fight", []console.Frame{more, gate, more, ready, prompt("daily_news"), prompt("red_dragon_inn"), town, woods, fight(20, true), more, forest(13, 14), town}, "\nE\n\nCRFLA\nR", true},
		{"town low HP", []console.Frame{town, stats("Traveller", 5), town}, "V\n", true},
		{"forest low HP", []console.Frame{woods, ready, forest(4, 15), town}, "V\nR", true},
		{"no fights", []console.Frame{town, ready, town, forest(20, 0), town}, "V\nFR", true},
		{"escape fails", []console.Frame{woods, ready, woods, fight(5, true), fight(3, true), forest(3, 14), town}, "V\nLRRR", true},
		{"turn cap", []console.Frame{woods, ready, woods, fight(20, true), fight(14, true)}, "V\nLA", false},
		{"wrong name", []console.Frame{town, stats("Other", 20)}, "V", false},
		{"challenge", []console.Frame{gate, ready, prompt("online_duel")}, "E\n", false},
		{"announcement", []console.Frame{town, ready, prompt("announcement")}, "V\n", false},
		{"registration", []console.Frame{gate, prompt("yes_no")}, "E", false},
		{"ambiguous event", []console.Frame{woods, ready, woods, more, prompt("input_step_4")}, "V\nL\n", false},
		{"not a monster", []console.Frame{woods, ready, woods, fight(12, false)}, "V\nL", false},
		{"missing forest stats", []console.Frame{town, ready, town, prompt("forest")}, "V\nF", false},
		{"busy", nil, "", false},
		{"terminal arrives", []console.Frame{town}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, p, o := seed(t)
			p.Games = []string{"lord-native"}
			o.Game, o.Heal = p.Games[0], false
			b := &lordBoard{fixture: base, screens: tc.frames}
			b.seat = tc.name == "busy"
			b.interrupt = tc.name == "terminal arrives"
			// An unexpected registration prompt must be refused even on an existing-only open.
			if tc.name == "turn cap" {
				o.Turns = 1
			}
			r, err := Play(t.Context(), b, p, o, nil)
			t.Log(r)
			if (err == nil) != tc.finished || (r.Status == "finished") != tc.finished || b.keys != tc.keys || strings.Contains(r.Recap, "Private mail") {
				t.Fatalf("%v, keys %q", err, b.keys)
			}
			if tc.name == "busy" {
				if !b.seat || b.closes != 0 || r.Console.Reason != console.Busy || len(b.reports) != 0 {
					t.Fatal("touched another console")
				}
				return
			}
			if b.closes != 1 || !r.Console.Closed || len(b.reports) != 1 || b.reports[0].Status != r.Status {
				t.Fatal("missing close or checkout")
			}
			if tc.finished && (!strings.Contains(r.Recap, "Town Square") || b.reports[0].Turns == nil) {
				t.Fatal("no confirmed return")
			}
		})
	}
}
