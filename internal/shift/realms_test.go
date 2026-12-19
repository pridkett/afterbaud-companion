package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/notebook"
)

type realmsFixture struct {
	*fixture
	scenario                  string
	opens, moves, reads, ends int
}

func (b *realmsFixture) GameSchema(_, tool string) json.RawMessage {
	props := map[string]string{
		"list_players":  `"after":{"type":"string"},"limit":{"type":"integer"}`,
		"start_session": `"ruler_id":{"type":"string"},"copy_to_bbs":{"type":["boolean","null"]}`,
		"get_overland":  `"session_id":{"type":"string"}`,
		"end_session":   `"session_id":{"type":"string"}`,
		"move_overland": `"session_id":{"type":"string"},"command_id":{"type":"string"},"expected_revision":{"type":"integer"},"to":{"type":"object"},"then":{"type":"array"},"full_scene":{"type":"boolean"},"safe_solo_cost":{"type":"integer"}`,
	}
	if b.scenario == "old worker" {
		delete(props, "move_overland")
	}
	return json.RawMessage(`{"type":"object","properties":{` + props[tool] + `}}`)
}
func (b *realmsFixture) Presence(ctx context.Context, game string) (link.Seats, error) {
	return link.Seats{Terminal: b.scenario == "terminal" || b.scenario == "takeover" && b.reads > 1}, nil
}
func (b *realmsFixture) StructuredCall(ctx context.Context, game, tool string, raw json.RawMessage, out any) error {
	b.t.Helper()
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil || game != "the-realms" {
		b.t.Fatal("wrong game or arguments")
	}
	if tool != "list_players" && tool != "start_session" && args["session_id"] != "private" {
		b.t.Fatal("wrong session")
	}
	encode := func(v string) error { return json.Unmarshal([]byte(v), out) }
	const here = `{"q":0,"r":0}`
	const near = `{"q":1,"r":0}`
	const fresh = `{"q":1,"r":-1}`
	const after = `{"remaining_movement":94,"location":{"revision":9,"hex":{"at":` + fresh + `}}}`
	switch tool {
	case "list_players":
		if b.scenario == "daily" {
			return encode(`{"rulers":[{"id":"ruler:exact","occupied":false}]}`)
		}
		if args["after"] == "" {
			return encode(`{"rulers":[{"name":"ruler:exact","id":"ruler:other","occupied":false}],"next":"second"}`)
		}
		if args["after"] != "second" {
			b.t.Fatal("wrong cursor")
		}
		if b.scenario == "busy" {
			return encode(`{"rulers":[{"id":"ruler:exact","occupied":true}]}`)
		}
		if b.scenario == "controller" {
			return encode(`{"rulers":[{"id":"ruler:exact","occupied":false}],"activity":{"controller":"mcp"}}`)
		}
		return encode(`{"rulers":[{"id":"ruler:exact","occupied":false}]}`)
	case "start_session":
		b.opens++
		if args["ruler_id"] != "ruler:exact" || len(args) != 1 {
			b.t.Fatal("wrong ruler or preference change")
		}
		return encode(`{"ruler_id":"ruler:exact","session_id":"private","world_id":"the-realms"}`)
	case "get_overland":
		b.reads++
		if b.moves > 0 {
			return encode(after)
		}
		origin, destination, revision, remaining, interior := here, fresh, 8, 96, ""
		switch b.scenario {
		case "stale":
			if b.reads == 1 {
				destination, revision = near, 7
			}
		case "empty":
			remaining = 0
		case "danger":
			destination = `{"q":7,"r":0}`
			origin = `{"q":6,"r":0}`
		case "inside":
			interior = "duel"
		case "missing revision":
			return encode(`{"remaining_movement":96,"location":{"hex":{"at":` + here + `}}}`)
		}
		return encode(fmt.Sprintf(`{"remaining_movement":%d,"location":{"revision":%d,"hex":{"at":%s},"interior":%q},"neighbors":[{"at":%s,"cost":2,"terrain":"grass"}]}`, remaining, revision, origin, interior, destination))
	case "move_overland":
		b.moves++
		dest, _ := json.Marshal(args["to"])
		if string(dest) != fresh || args["command_id"] == "" || args["expected_revision"] != float64(8) || args["safe_solo_cost"] != float64(2) || len(args) != 5 {
			b.t.Fatal("wrong movement order", string(raw))
		}
		id := args["command_id"]
		if b.scenario == "wrong receipt" {
			id = "unrelated"
		}
		return encode(fmt.Sprintf(`{"cost":2,"command_id":%q,"view":%s}`, id, after))
	case "end_session":
		b.ends++
		return encode(`{}`)
	default:
		b.t.Fatal("unexpected tool", tool)
	}
	return nil
}

func TestRealmsExploration(t *testing.T) {
	for _, tc := range []struct {
		name               string
		opens, moves, ends int
		summary            string
	}{
		{"busy", 0, 0, 0, ""}, {"controller", 0, 0, 0, ""}, {"terminal", 0, 0, 0, ""}, {"wrong ID", 0, 0, 0, ""}, {"create", 0, 0, 0, ""}, {"old worker", 0, 0, 0, ""},
		{"takeover", 1, 0, 1, ""}, {"missing revision", 1, 0, 1, ""}, {"wrong receipt", 1, 1, 0, ""},
		{"stale", 1, 1, 1, "Explored one hex"}, {"empty", 1, 0, 1, "No movement"}, {"low budget", 1, 0, 1, "No safe"}, {"danger", 1, 0, 1, "No safe"}, {"inside", 1, 0, 1, "encounter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, p, o := seed(t)
			b := &realmsFixture{fixture: base, scenario: tc.name}
			o.Game, o.Character, o.Heal = "the-realms", "ruler:exact", false
			p.Games = []string{o.Game}
			switch tc.name {
			case "wrong ID":
				o.Character = "exact"
			case "create":
				o.Create = true
			case "low budget":
				o.Turns = 1
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if b.opens != tc.opens || b.moves != tc.moves || b.ends != tc.ends || (err == nil) != (tc.summary != "") {
				t.Fatalf("%+v %v opens=%d moves=%d ends=%d", r, err, b.opens, b.moves, b.ends)
			}
			if tc.name == "wrong receipt" && (!r.Console.Pending || len(b.reports) != 0) {
				t.Fatal("uncertain receipt did not block writes")
			}
			if tc.summary == "" {
				return
			}
			if !strings.Contains(r.Recap, tc.summary) || r.Report != "checkout verified" || !r.Console.Closed || len(b.reports) != 1 || strings.Contains(b.reports[0].Summary, "ruler:exact") {
				t.Fatal(r, b.reports)
			}
			book, err := notebook.Open(p, o.Game, o.Character)
			if err != nil {
				t.Fatal(err)
			}
			notes, err := book.Read()
			if err != nil || notes.Goals == "" || !strings.Contains(notes.Recaps, tc.summary) || tc.name == "stale" && !strings.Contains(notes.Goals, "(1, -1)") {
				t.Fatal("missing saved objective", err, notes)
			}
		})
	}
}
