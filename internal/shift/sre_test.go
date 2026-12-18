package shift

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/profile"
)

// A saved spending turn with one food planet available to order.
type sreBoard struct {
	*fixture
	prompts     []string
	views       []sreView
	inputs      []string
	closeReason string
}

func solarSeed(t *testing.T) (*sreBoard, profile.Profile, Options) {
	b, p, o := seed(t)
	p.Games = []string{"sre"}
	o.Game, o.Galaxy, o.Character, o.Heal, o.FoodPlanetCredits = "sre", "North", "Testonia", false, 1900
	g := sreView{Galaxy: o.Galaxy, Empire: o.Character, Phase: new(11), Credits: new(1000000), Planets: new(27), Net: new(0), Turns: new(3), Progress: new(true), Rows: []sreRow{{Key: "4", Label: "Play SRE!"}}}
	spend := g
	spend.Rows = []sreRow{{Key: "6", Label: "Colonize Planets", Price: new(1896), Owned: new(27)}}
	market := g
	market.Rows = []sreRow{{Key: "F", Label: "Food", Owned: new(1)}}
	market.Available = new(273)
	count := g
	count.Label = "Food"
	count.Rows = nil
	receipt := spend
	receipt.Credits, receipt.Planets, receipt.Net = new(998104), new(28), new(1)
	receipt.Rows = []sreRow{{Key: "6", Label: "Colonize Planets", Price: new(1896), Owned: new(28)}}
	return &sreBoard{fixture: b, prompts: []string{"system_menu", "galaxy_menu", "government_spending", "planet_type", "planet_count", "planet_type", "government_spending"},
		views: []sreView{{Galaxy: o.Galaxy, Rows: []sreRow{{Key: "2", Label: "Visit the Galaxy"}}}, g, spend, market, count, receipt, receipt}}, p, o
}

func (b *sreBoard) ConsoleCall(_ context.Context, game, tool string, raw json.RawMessage, out any) error {
	var a struct {
		Existing bool `json:"existing_only"`
		New      bool `json:"new_only"`
		Step     int
		Keys     string
		Prompt   string `json:"expect_prompt"`
	}
	if game != "sre" || json.Unmarshal(raw, &a) != nil {
		b.t.Fatal("wrong game or malformed call")
	}
	f := console.Frame{Session: "seat", Step: a.Step}
	switch tool {
	case "open_console":
		if !a.Existing || !a.New {
			b.t.Fatal("unsafe open")
		}
		if b.blocked {
			f.Done, f.Reason = true, "world_busy"
		}
	case "console_input":
		if a.Step != len(b.inputs)+1 || a.Prompt != b.prompts[a.Step-1] {
			b.t.Fatal("unguarded key")
		}
		b.inputs = append(b.inputs, a.Keys)
	case "close_console":
		f.Done, f.Reason = true, b.closeReason
	default:
		b.t.Fatal(tool)
	}
	if !f.Done {
		f.Ready = true
		f.Prompt = b.prompts[a.Step]
		f.State, _ = json.Marshal(b.views[a.Step])
		if f.Prompt == "planet_count" {
			f.Default, f.Max = new(0), new(3)
		}
	}
	b.seat = !f.Done
	*out.(*console.Frame) = f
	return nil
}

func TestSRESeparateGalaxies(t *testing.T) {
	b, p, o := solarSeed(t)
	first, err := Play(t.Context(), b, p, o, nil)
	if err != nil || !slices.Equal(b.inputs, []string{"2", "4", "6", "F", "1\n", "Q"}) || !strings.Contains(first.Recap, "998104") || !first.Console.Closed {
		t.Fatal(first, err, b.inputs)
	}
	b.inputs = nil
	b.views[1].Net = new(1)
	b.views[1].Credits, b.views[1].Planets = new(998104), new(28)
	second, err := Play(t.Context(), b, p, o, nil)
	if err != nil || !slices.Equal(b.inputs, []string{"2"}) || !strings.Contains(second.Recap, "Prior planet") || first.ID == second.ID {
		t.Fatal(second, err, b.inputs)
	}
	b.inputs = nil
	o.Galaxy = "South"
	b.views[0].Galaxy, b.views[1].Galaxy = o.Galaxy, o.Galaxy
	b.views[1].Phase, b.views[1].Credits = new(14), new(200)
	third, err := Play(t.Context(), b, p, o, nil)
	if err != nil || !slices.Equal(b.inputs, []string{"2"}) || len(b.reports) != 3 || b.reports[0].Turns == nil || *b.reports[0].Turns != 3 || third.ID == second.ID {
		t.Fatal(third, err, b.inputs)
	}
	for _, galaxy := range []string{"North", "South"} {
		book, err := notebook.Open(p, o.Game, CharacterKey(galaxy, o.Character))
		if err != nil {
			t.Fatal(err)
		}
		n, err := book.Read()
		if err != nil || strings.Contains(n.Recaps, "998104") != (galaxy == "North") || strings.Contains(n.Recaps, "Phase 14") != (galaxy == "South") {
			t.Fatal(galaxy, err, n.Recaps)
		}
	}
}

func TestSREStops(t *testing.T) {
	for _, tc := range []struct {
		name     string
		keys     string
		finished bool
	}{
		{"busy", "", false},
		{"wrong galaxy", "", false},
		{"wrong empire", "2", false},
		{"join", "2", false},
		{"phase changed", "24", false},
		{"attack", "24", false},
		{"diplomacy", "24", false},
		{"cap", "24", true},
		{"no purchase", "2", true},
		{"changed balance", "246F", false},
		{"wrong planet", "246F", false},
		{"bad receipt", "246F1\n", false},
		{"stale hangup", "246F1\nQ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, p, o := solarSeed(t)
			switch tc.name {
			case "busy":
				b.blocked = true
			case "wrong galaxy":
				b.views[0].Galaxy = "South"
			case "wrong empire":
				b.views[1].Empire = "Other"
			case "join":
				b.views[1].Rows[0].Label = "Join this Game"
			case "phase changed":
				b.views[2].Phase = new(12)
			case "attack":
				b.prompts[2] = "attack_message"
			case "diplomacy":
				b.prompts[2] = "diplomacy"
			case "cap":
				o.FoodPlanetCredits = 1895
			case "no purchase":
				o.FoodPlanetCredits = 0
			case "changed balance":
				b.views[4].Credits = new(1500)
			case "wrong planet":
				b.views[4].Label = "Ore"
			case "bad receipt":
				b.views[5].Net = new(0)
			case "stale hangup":
				b.closeReason = "world_changed"
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if strings.Join(b.inputs, "") != tc.keys || (err == nil) != tc.finished || b.seat || strings.Contains(r.Recap, "One food planet for") {
				t.Fatal(r, err, b.inputs)
			}
		})
	}
}
