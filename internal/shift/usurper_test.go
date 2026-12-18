package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/profile"
)

// Keep the same board, permission, reporting and seat checks as The PIT!
// while replaying independent Usurper prompts and receipts.
type dungeonFixture struct {
	*fixture
	frames    []console.Frame
	interrupt context.CancelFunc
}

func (b *dungeonFixture) ConsoleCall(_ context.Context, game, tool string, raw json.RawMessage, out any) error {
	var a struct {
		Session, Keys string
		Step          int
		New           bool   `json:"new_only"`
		Existing      bool   `json:"existing_only"`
		Prompt        string `json:"expect_prompt"`
	}
	if json.Unmarshal(raw, &a) != nil || game != "usurper-go" {
		b.t.Fatal("malformed game call")
	}
	if tool != "open_console" && a.Session != "private" {
		b.t.Fatal("wrong session")
	}
	f := console.Frame{Done: true}
	switch tool {
	case "open_console":
		if !a.New || a.Existing == b.create {
			b.t.Fatal("unguarded open")
		}
	case "console_input":
		if a.Step != len(b.keys)+1 || a.Prompt != b.frames[len(b.keys)].Prompt || len(a.Keys) != 1 {
			b.t.Fatal("unguarded key")
		}
		b.keys += a.Keys
		if b.interrupt != nil {
			b.interrupt()
		}
	case "close_console":
	default:
		b.t.Fatal("unexpected tool", tool)
	}
	if tool != "close_console" {
		if a.Step >= len(b.frames) {
			b.t.Fatal("extra key after", b.keys)
		}
		f = b.frames[a.Step]
		f.Ready = !f.Done
	}
	f.Session, f.Step = "private", a.Step
	b.seat = !f.Done
	*out.(*console.Frame) = f
	return nil
}

func dungeonSeed(t *testing.T) (*dungeonFixture, profile.Profile, Options) {
	b, p, o := seed(t)
	o.Game, o.Heal = "usurper-go", false
	p.Games = []string{o.Game}
	town := console.Frame{Prompt: "main_street", State: json.RawMessage(`{"name":"Traveller","hp":25,"max_hp":25,"level":1,"floor":1,"fights_left":25,"gold":20}`)}
	combat := console.Frame{Prompt: "dungeon_combat", Text: "secret transcript", State: json.RawMessage(`{"name":"Traveller","hp":25,"max_hp":25,"level":1,"floor":1,"fights_left":24,
 "enemies":[{"index":1,"selected":true,"name":"secret enemy","hp":8}],
 "actions":[{"tool":"dungeon_action","choice":"attack","label":"Attack"},{"tool":"dungeon_action","choice":"retreat","label":"Retreat (50% chance of failure, lose 3-12 HP)"}]}`)}
	end := console.Frame{Prompt: "main_street", State: json.RawMessage(`{"name":"Traveller","hp":25,"max_hp":25,"level":1,"floor":1,"fights_left":24,"gold":30}`), Round: json.RawMessage(`{"damage_taken":0,"gold_gained":10}`)}
	return &dungeonFixture{fixture: b, frames: []console.Frame{town, combat, end}}, p, o
}

func TestUsurperSolo(t *testing.T) {
	for _, register := range []bool{false, true} {
		t.Run(fmt.Sprint("register=", register), func(t *testing.T) {
			b, p, o := dungeonSeed(t)
			want := "FA"
			if register {
				b.create, o.Create = true, true
				var prompts []console.Frame
				for i := 0; i <= len(o.Character); i++ {
					prompts = append(prompts, console.Frame{Prompt: "character_name", Text: o.Character[max(0, i-1):i], State: json.RawMessage(fmt.Sprintf(`{"length":%d}`, i))})
				}
				prompts = append(prompts,
					console.Frame{Prompt: "character_race", Text: "Race\n  5  Troll     HP 20  Str 7"},
					console.Frame{Prompt: "character_profession", Text: "Profession\n  3  Barbarian HP +5 Str +5"},
					console.Frame{Prompt: "character_gender", Text: "Gender\n  F  Female"},
					console.Frame{Prompt: "character_customize", Text: "Customize your description, menus and battle phrases? (y/N)"})
				b.frames = append(prompts, b.frames...)
				want = o.Character + "\r53FNFA"
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if err != nil || r.Status != "finished" || b.keys != want || b.seat || !r.Console.Closed || r.Report != "checkout verified" {
				t.Fatal(r, err, b.keys)
			}
			if len(b.reports) != 1 || b.reports[0].Turns == nil || *b.reports[0].Turns != 24 {
				t.Fatal("wrong checkout")
			}
			data, _ := json.Marshal(b.reports)
			if strings.Contains(string(data), "secret") || strings.Contains(string(data), o.Character) {
				t.Fatal("private report")
			}
		})
	}
}

func TestUsurperStop(t *testing.T) {
	for _, tc := range []struct {
		name, keys string
		change     func(*dungeonFixture)
	}{
		{"registration denied", "", func(b *dungeonFixture) { b.frames[0].Prompt = "character_name" }},
		{"saved fight", "", func(b *dungeonFixture) { b.frames = b.frames[1:] }},
		{"challenge", "", func(b *dungeonFixture) { b.frames[0].Prompt = "duel_challenge" }},
		{"duel", "F", func(b *dungeonFixture) { b.frames[1].Prompt = "duel_active" }},
		{"party", "F", func(b *dungeonFixture) { b.frames[1].Prompt = "expedition_combat" }},
		{"visitor", "F", func(b *dungeonFixture) { b.frames[1].Prompt = "dungeon_visitor" }},
		{"alias", "F", func(b *dungeonFixture) {
			b.frames[1].State = json.RawMessage(strings.Replace(string(b.frames[1].State), "Traveller", "Other", 1))
		}},
		{"action", "F", func(b *dungeonFixture) {
			b.frames[1].State = json.RawMessage(strings.Replace(string(b.frames[1].State), "Attack", "Challenge", 1))
		}},
		{"missing receipt", "FA", func(b *dungeonFixture) { b.frames[2].Round = nil }},
		{"interrupted", "F", func(*dungeonFixture) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, p, o := dungeonSeed(t)
			tc.change(b)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "interrupted" {
				b.interrupt = cancel
			}
			book, err := notebook.Open(p, o.Game, o.Character)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := book.Prepare(); err != nil {
				t.Fatal(err)
			}
			if err := book.Record(notebook.Update{Goals: "Visit the bank"}); err != nil {
				t.Fatal(err)
			}
			r, err := Play(ctx, b, p, o, nil)
			if err == nil || b.keys != tc.keys || b.seat || !r.Console.Closed || r.Status == "finished" {
				t.Fatal(r, err, b.keys)
			}
			n, err := book.Read()
			if err != nil || !strings.Contains(n.Goals, "Visit the bank") || strings.Contains(n.Recaps, "secret") {
				t.Fatal("private checkpoint", err)
			}
			p.AccountID = "other"
			other, err := notebook.Open(p, o.Game, o.Character)
			if err != nil {
				t.Fatal(err)
			}
			if otherNotes, err := other.Prepare(); err != nil || otherNotes.Goals != "" || otherNotes.Recaps != "" {
				t.Fatal("cross-account notes", err)
			}
		})
	}
}

func TestUsurperRetreat(t *testing.T) {
	for _, turns := range []int{1, 2} {
		b, p, o := dungeonSeed(t)
		o.Turns = turns
		hurt := b.frames[1]
		hurt.State = json.RawMessage(strings.Replace(string(hurt.State), `"hp":25`, `"hp":5`, 1))
		hurt.Round = json.RawMessage(`{"damage_taken":20,"gold_gained":0}`)
		end := console.Frame{Prompt: "main_street", State: json.RawMessage(`{"name":"Traveller","hp":5,"max_hp":25,"level":1,"floor":1,"fights_left":24,"gold":20}`), Round: json.RawMessage(`{"damage_taken":0,"gold_gained":0}`)}
		b.frames = append(b.frames[:2], hurt, end)
		r, err := Play(t.Context(), b, p, o, nil)
		if !r.Console.Closed || (err == nil) != (turns == 2) || b.keys != "FAR"[:turns+1] {
			t.Fatal(r, err, b.keys)
		}
	}
}

func TestUsurperDefeat(t *testing.T) {
	b, p, o := dungeonSeed(t)
	b.frames[2] = console.Frame{Done: true, Reason: "death", Round: json.RawMessage(`{"damage_taken":31,"gold_lost":20,"gold_gained":0}`)}
	r, err := Play(t.Context(), b, p, o, nil)
	if err != nil || b.seat || !r.Console.Closed || b.keys != "FA" || !strings.Contains(r.Recap, "HP 0/25, lost 20 gold") || len(b.reports) != 1 || b.reports[0].Feedback != "" {
		t.Fatal(r, err)
	}
}
