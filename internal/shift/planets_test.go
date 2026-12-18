package shift

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"afterbaud-companion/internal/link"
)

type planetsFixture struct {
	*fixture
	scenario, request string
	reads, writes     int
}

func (b *planetsFixture) GameSchema(_, tool string) json.RawMessage {
	switch tool {
	case "report":
		if b.scenario == "missing report" {
			return nil
		}
		return json.RawMessage(`{"type":"object","properties":{"offset":{"type":"integer"}}}`)
	case "draft_hold":
		const schema = `{"type":"object","properties":{"ship":{"type":"integer"},"expected_revision":{"type":"string"},"action_id":{"type":"string"}},"required":["ship","expected_revision","action_id"]}`
		switch b.scenario {
		case "old worker":
			return nil
		case "optional action":
			return json.RawMessage(strings.Replace(schema, `,"action_id"]`, `]`, 1))
		case "wrong schema":
			return json.RawMessage(strings.Replace(schema, "integer", "string", 1))
		}
		return json.RawMessage(schema)
	}
	b.t.Fatal("unexpected discovery", tool)
	return nil
}

func (b *planetsFixture) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Console: b.scenario == "console", Terminal: b.scenario == "takeover" && b.reads == 2}, nil
}

func (b *planetsFixture) StructuredCall(_ context.Context, game, tool string, raw json.RawMessage, out any) error {
	if game != planetsID {
		b.t.Fatal("wrong game")
	}
	switch tool {
	case "report":
		b.reads++
		if string(raw) != "{}" {
			b.t.Fatal("unexpected report arguments")
		}
		score := map[string]any{"Seat": 1, "Name": "Captain", "Worlds": 5, "Fleet": 2, "Bot": false, "Ready": false, "Defeated": false}
		view := map[string]any{"Season": 4, "Turn": 8, "Seat": 1, "Revision": "4-8-1-9",
			"Scores": []any{score}, "News": []string{"private text"}, "Paused": false, "Winner": 0,
			"Clock": map[string]int{"Deadline": 0}, "Ships": []any{map[string]int{"ID": 99, "Owner": 1}}, "Orders": nil,
		}
		if b.writes > 0 {
			view["Revision"] = "4-8-1-10"
			view["Orders"] = []holdOrder{{"hold", 99}}
		}
		switch b.scenario {
		case "no captain":
			view["Seat"] = 0
		case "wrong captain":
			score["Name"] = "captain"
		case "bot":
			score["Bot"] = true
		case "ready":
			score["Ready"] = true
		case "defeated":
			score["Defeated"] = true
		case "paused":
			view["Paused"] = true
		case "won":
			view["Winner"] = 1
		case "expired":
			view["Clock"] = map[string]int{"Deadline": 1}
		case "missing draft":
			delete(view, "Orders")
		case "occupied":
			view["Orders"] = []holdOrder{{"fly", 99}}
		case "foreign ship":
			view["Ships"] = []any{map[string]int{"ID": 99, "Owner": 2}}
		case "unknown revision":
			view["Revision"] = "4-8-1-9-beta"
		case "wrong seat":
			view["Revision"] = "4-8-2-9"
		case "stale":
			if b.reads > 1 {
				view["Revision"] = "4-8-1-10"
			}
		case "late pause":
			if b.reads > 1 {
				view["Paused"] = true
			}
		case "host changed":
			if b.writes > 0 {
				view["Turn"] = 9
				view["Revision"] = "4-9-1-10"
			}
		case "submitted":
			if b.writes > 0 {
				score["Ready"] = true
			}
		case "no proof":
			if b.writes > 0 {
				view["Orders"] = nil
			}
		}
		data, err := json.Marshal(view)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	case "draft_hold":
		b.writes++
		var req holdRequest
		if json.Unmarshal(raw, &req) != nil || req.ID == "" || req.Ship != 99 || req.Before != "4-8-1-9" || b.reads < 2 {
			b.t.Fatal("unverified hold")
		}
		if b.writes == 1 {
			b.request = string(raw)
		}
		if b.request != string(raw) {
			b.t.Fatal("changed replay")
		}
		if b.scenario == "lost" || b.scenario == "retry" && b.writes == 1 {
			return errors.New("lost receipt")
		}
		reply := map[string]any{"action_id": req.ID, "ship": 99, "revision": "4-8-1-10"}
		switch b.scenario {
		case "wrong ID":
			reply["action_id"] = "other"
		case "wrong ship":
			reply["ship"] = 1
		case "wrong version":
			reply["revision"] = "4-8-1-11"
		}
		data, err := json.Marshal(reply)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	}
	b.t.Fatal("unexpected game tool", tool)
	return nil
}

func TestPlanets(t *testing.T) {
	for _, tc := range []struct {
		name             string
		writes           int
		success, pending bool
	}{
		{"survey", 0, true, false}, {"draft", 1, true, false}, {"retry", 2, true, false},
		{"lost", 2, false, true}, {"wrong ID", 1, false, true}, {"wrong ship", 1, false, true}, {"wrong version", 1, false, true},
		{"host changed", 1, false, false}, {"no proof", 1, false, false}, {"submitted", 1, false, false},
		{name: "old worker"}, {name: "missing report"}, {name: "optional action"}, {name: "wrong schema"},
		{name: "no captain"}, {name: "wrong captain"}, {name: "bot"}, {name: "defeated"}, {name: "ready"},
		{name: "expired"}, {name: "won"}, {name: "paused"}, {name: "missing draft"}, {name: "occupied"}, {name: "foreign ship"},
		{name: "unknown revision"}, {name: "wrong seat"}, {name: "stale"}, {name: "late pause"}, {name: "takeover"}, {name: "console"}, {name: "create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, p, o := seed(t)
			b := &planetsFixture{fixture: base, scenario: tc.name}
			o.Game, o.Character, o.HoldShip, o.Heal = planetsID, "Captain", 99, false
			p.Games = []string{o.Game}
			if tc.name == "survey" {
				o.HoldShip = 0
			}
			o.Create = tc.name == "create"
			r, err := Play(t.Context(), b, p, o, nil)
			if (err == nil) != tc.success || r.Console.Pending != tc.pending || b.writes != tc.writes || r.Calls != 0 || r.Console.Turns != nil || b.keys != "" {
				t.Fatalf("result=%+v err=%v reads=%d writes=%d", r, err, b.reads, b.writes)
			}
			switch tc.name {
			case "old worker", "missing report", "optional action", "wrong schema", "create", "console":
				if b.reads != 0 {
					t.Fatal("read before preflight")
				}
			case "survey":
				if b.reads != 1 || !strings.Contains(r.Recap, "5 worlds, 2 ships") {
					t.Fatal(r)
				}
			}
			if tc.pending && len(b.reports) != 0 {
				t.Fatal("filed unresolved action")
			}
			if tc.success && (!r.Console.Closed || r.Report != "checkout verified" || len(b.reports) != 1 || b.reports[0].Summary != "Playtest finished. No problems recorded." || b.reports[0].Feedback != "" || b.reports[0].Turns != nil) {
				t.Fatal(r, b.reports)
			}
			for _, c := range b.reports {
				data, _ := json.Marshal(c)
				for _, private := range []string{"Captain", "private text", "99", "4-8-1", "action_id", "hold"} {
					if strings.Contains(string(data), private) {
						t.Fatal("private data in checkout", c)
					}
				}
			}
		})
	}
}
