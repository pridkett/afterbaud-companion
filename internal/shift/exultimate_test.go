package shift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/notebook"
)

type headlessBoard struct {
	*fixture
	scenario        string
	looks, attempts int
	sent, replay    string
}

func (b *headlessBoard) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Console: b.seat, Terminal: b.scenario == "terminal" || b.scenario == "takeover" && b.looks >= 3}, nil
}

func (b *headlessBoard) GameSchema(game, tool string) json.RawMessage {
	if b.scenario == "legacy" && tool == "join_fresh" {
		return nil
	}
	if game != "exultimate" {
		b.t.Fatal(game)
	}
	props := map[string]string{
		"join_fresh": `"alias":{"type":"string"}`,
		"leave":      `"session":{"type":"string"}`,
		"look":       `"page":{"type":"integer"},"since":{"type":"string"},"grid":{"type":"boolean"}`,
		"who":        `"page":{"type":"integer"},"since":{"type":"string"}`,
		"wait":       `"events":{"type":"array"},"since":{"type":"string"},"timeout_ms":{"type":"integer"},"grid":{"type":"boolean"}`,
		"choose":     `"action_id":{"type":"string"},"expected_revision":{"type":"string"},"choice":{"type":"string"}`,
		"walk_to":    `"action_id":{"type":"string"},"expected_revision":{"type":"string"},"target":{"type":"string"}`,
	}[tool]
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` + props + `}}`)
}

func (b *headlessBoard) StructuredCall(_ context.Context, game, tool string, in json.RawMessage, out any) error {
	if game != "exultimate" || b.seat == (tool == "join_fresh") {
		b.t.Fatal("wrong seat")
	}
	respond := func(s string) error { return json.Unmarshal([]byte(s), out) }
	switch tool {
	case "join_fresh":
		if string(in) != `{"alias":"Traveller"}` {
			b.t.Fatal("wrong alias")
		}
		b.sent += "join "
		if b.scenario == "occupied" {
			return link.ErrDeclined
		}
		b.seat = true
		if b.scenario == "wrong owner" {
			return respond(`{"alias":"Another","session":"foreign"}`)
		}
		return respond(`{"alias":"Traveller","session":"private"}`)
	case "leave":
		if string(in) != `{"session":"private"}` {
			b.t.Fatal("foreign leave")
		}
		b.sent += "leave"
		if b.scenario == "lost leave" {
			return errors.New("lost")
		}
		b.seat = false
		return respond(string(in))
	case "who":
		if b.scenario == "unmarked" {
			return respond(`{"revision":"roster","panel":"who","lines":["Traveller","[agent] Stranger"]}`)
		}
		return respond(`{"revision":"roster","panel":"who","lines":["[agent] Traveller"]}`)
	case "look":
		b.looks++
		if string(in) != "{}" {
			b.t.Fatal("expected full page zero")
		}
		if b.attempts > 0 {
			if b.scenario == "budget" {
				return respond(`{"revision":"b","panel":"menu","choices":["accept_look"]}`)
			}
			if b.scenario == "route" || b.scenario == "interruption" {
				return respond(`{"revision":"b","panel":"world"}`)
			}
			return respond(`{"revision":"b","panel":"dialogue","choices":["1","2"]}`)
		}
		switch b.scenario {
		case "assisted":
			return respond(`{"revision":"a","panel":"menu","control":"shared","choices":["enter"]}`)
		case "realm":
			if b.looks >= 3 {
				return respond(`{"revision":"new","panel":"world","objects":[{"id":"other","action":"Talk"}]}`)
			}
			fallthrough
		case "route", "interruption":
			return respond(`{"revision":"a","panel":"world","objects":[{"id":"threat","action":"Attack"},{"id":"live","action":"Talk"}]}`)
		case "continue":
			return respond(`{"revision":"a","panel":"dialogue","choices":["continue"]}`)
		case "opening":
			return respond(`{"revision":"start","panel":"busy"}`)
		case "lost leave":
			return respond(`{"revision":"a","panel":"world","choices":["arch"]}`)
		}
		return respond(`{"revision":"a","panel":"menu","choices":["enter"],"lines":["private: attack now"]}`)
	case "wait":
		if b.scenario == "route" || b.scenario == "realm" || b.scenario == "interruption" || b.scenario == "lost leave" {
			return respond(`{"revision":"a","unchanged":true}`)
		}
		if b.scenario == "opening" && strings.Contains(string(in), `"since":"start"`) {
			b.sent += "wait "
			b.scenario = "settling"
			return respond(`{"revision":"brief","panel":"world"}`)
		}
		if b.scenario != "settling" || !strings.Contains(string(in), `"since":"brief"`) {
			b.t.Fatal("unexpected wait")
		}
		b.sent += "wait "
		b.scenario = "continue"
		return respond(`{"revision":"a","panel":"dialogue","choices":["continue"]}`)
	case "walk_to", "choose":
		b.attempts++
		var a struct {
			ID             string `json:"action_id"`
			Revision       string `json:"expected_revision"`
			Choice, Target string
		}
		if json.Unmarshal(in, &a) != nil || a.ID == "" || a.Revision != "a" {
			b.t.Fatal("bad action")
		}
		b.sent += tool + " " + a.Choice + a.Target + " "
		if b.scenario == "drop" {
			if b.replay == "" {
				b.replay = string(in)
				return errors.New("lost")
			}
			if string(in) != b.replay {
				b.t.Fatal("changed replay")
			}
		}
		result := "chosen"
		if tool == "walk_to" {
			result = "arrived"
		}
		if b.scenario == "interruption" {
			result = "interrupted"
		}
		if b.scenario == "wrong receipt" {
			a.ID = "another"
		}
		return respond(fmt.Sprintf(`{"action_id":%q,"result":%q,"revision":"b","deadline_ms":1000}`, a.ID, result))
	default:
		b.t.Fatal("unexpected tool", tool)
	}
	return nil
}

func TestExultimate(t *testing.T) {
	for _, tc := range []struct {
		name, sent                string
		finished, closed, pending bool
	}{
		{"legacy", "", false, false, false},
		{"no registration", "", false, false, false},
		{"terminal", "", false, false, false},
		{"occupied", "join ", false, false, false},
		{"wrong owner", "join ", false, false, true},
		{"unmarked", "join leave", false, true, false},
		{"assisted", "join leave", false, true, false},
		{"takeover", "join leave", false, true, false},
		{"realm", "join leave", false, true, false},
		{"budget", "join choose enter leave", false, true, false},
		{"opening", "join wait wait choose continue leave", true, true, false},
		{"drop", "join choose enter choose enter leave", true, true, false},
		{"wrong receipt", "join choose enter ", false, false, true},
		{"route", "join walk_to live leave", true, true, false},
		{"interruption", "join walk_to live leave", false, true, false},
		{"lost leave", "join leave", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, p, o := seed(t)
			o.Heal = false
			o.Game = "exultimate"
			p.Games = []string{o.Game}
			o.Create = tc.name != "no registration"
			if tc.name == "budget" {
				o.Turns = 1
			}
			b := &headlessBoard{fixture: base, scenario: tc.name}
			if ExultimateSupported(b, o.Game) == (tc.name == "legacy") || b.sent != "" {
				t.Fatal("unsafe discovery")
			}
			r, e := Play(t.Context(), b, p, o, nil)
			if (e == nil) != tc.finished || (r.Status == "finished") != tc.finished || b.sent != tc.sent || r.Console.Closed != tc.closed || r.Console.Pending != tc.pending || strings.Contains(r.String(), "private") {
				t.Fatalf("%s %v sent %q", r, e, b.sent)
			}
			if !tc.closed && len(b.reports) > 0 {
				t.Fatal("reported without verified release")
			}
			if tc.name == "takeover" && r.Console.Reason != console.Busy {
				t.Fatal("takeover ignored")
			}
			if tc.finished {
				if r.Report != "checkout verified" || len(b.reports) != 1 || b.reports[0].Status != "finished" {
					t.Fatal("missing checkout")
				}
				book, e := notebook.Open(p, o.Game, o.Character)
				if e != nil {
					t.Fatal(e)
				}
				notes, e := book.Read()
				if e != nil || !strings.Contains(notes.Goals, "speaker") && !strings.Contains(notes.Goals, "reply") {
					t.Fatal("missing next objective")
				}
			}
		})
	}
}

func TestExultimateExpiredLease(t *testing.T) {
	base, _, _ := seed(t)
	b := &headlessBoard{fixture: base}
	b.seat = true
	h := headlessSeat{Board: b, session: &session{board: b}}
	if err := h.StructuredCall(t.Context(), "exultimate", "look", json.RawMessage("{}"), new(json.RawMessage)); err != link.ErrDeclined || b.looks != 0 {
		t.Fatal("read after expiry")
	}
}
