package shift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

func init() {
	registerJob("the-realms", exploreRealms)
	RegisterSolo("the-realms", RealmsSupported)
}

var realmsList = structured.Tool{Kind: structured.Free, Fields: map[string]string{"after": "string", "limit": "integer"}}

func realmsTools() map[string]structured.Tool {
	return map[string]structured.Tool{
		"start_session": {Kind: structured.Open, Fields: map[string]string{"ruler_id": "string", "copy_to_bbs": "boolean"}},
		"get_overland":  {Kind: structured.Free, Fields: map[string]string{"session_id": "string"}},
		"move_overland": {Kind: structured.Write, ID: "command_id", ReplayFor: time.Minute, Ack: realmsReceipt,
			Fields: map[string]string{"session_id": "string", "command_id": "string", "expected_revision": "integer", "then": "array", "to": "object", "full_scene": "boolean", "safe_solo_cost": "integer"}},
		"end_session": {Kind: structured.Close, Fields: map[string]string{"session_id": "string"}, Ack: func(_ journal.Intent, raw json.RawMessage) journal.Outcome {
			// end_session returns an empty object only on success.
			var result map[string]json.RawMessage
			if json.Unmarshal(raw, &result) == nil && result != nil && len(result) == 0 {
				return journal.Applied
			}
			return journal.Unknown
		}},
	}
}

// RealmsSupported checks the installed solo movement contract without opening a ruler.
func RealmsSupported(b interface {
	GameSchema(string, string) json.RawMessage
}, game string) bool {
	if game != "the-realms" || !structured.Supported(b.GameSchema(game, "list_players"), realmsList) {
		return false
	}
	for name, tool := range realmsTools() {
		if !structured.Supported(b.GameSchema(game, name), tool) {
			return false
		}
	}
	return true
}

// list_players is account-scoped. Occupancy on any page rules out a
// second controller in this world, even for a different ruler.
func availableRuler(ctx context.Context, s *session, b structured.Board) string {
	if !RealmsSupported(b, s.opts.Game) {
		return structured.Unsupported
	}
	cursor := ""
	found := false
	for range 64 {
		var page struct {
			Rulers []struct {
				ID       string
				Occupied *bool
			}
			Next     string
			Activity struct{ Controller string }
		}
		args, _ := json.Marshal(map[string]any{"after": cursor, "limit": 100})
		err := s.run.Dispatch(ctx, policy.Operation{Action: policy.Observe, Cost: policy.Cost{Known: true}}, func(ctx context.Context) error {
			return b.StructuredCall(ctx, s.opts.Game, "list_players", args, &page)
		})
		if err != nil {
			return structured.Denied
		}
		if page.Activity.Controller != "" {
			return console.Busy
		}
		for _, r := range page.Rulers {
			if r.Occupied == nil || r.ID == "" {
				return structured.Invalid
			}
			if *r.Occupied {
				return console.Busy
			}
			if r.ID == s.opts.Character {
				if found {
					return structured.Invalid
				}
				found = true
			}
		}
		if page.Next == "" {
			if found {
				return ""
			}
			return structured.Denied
		}
		if page.Next == cursor || len(page.Next) > 1024 {
			return structured.Invalid
		}
		cursor = page.Next
	}
	return structured.Invalid
}

type realmsHex struct {
	Q int `json:"q"`
	R int `json:"r"`
}

// Both coordinates can legitimately be zero.
func (h *realmsHex) UnmarshalJSON(raw []byte) error {
	var v struct{ Q, R *int }
	if json.Unmarshal(raw, &v) != nil || v.Q == nil || v.R == nil {
		return errors.New("missing coordinate")
	}
	h.Q, h.R = *v.Q, *v.R
	return nil
}

func (h realmsHex) distance(to realmsHex) int {
	q, r := h.Q-to.Q, h.R-to.R
	return max(q, -q, r, -r, q+r, -q-r)
}

type realmsTile struct {
	At      *realmsHex
	Terrain string
	Cost    int
}

type realmsView struct {
	Location struct {
		Hex      realmsTile
		Revision *int64
		Interior string
	}
	Neighbors []realmsTile
	Remaining *int `json:"remaining_movement"`
}

func (v realmsView) valid() bool {
	return v.Location.Hex.At != nil && v.Location.Revision != nil && *v.Location.Revision >= 0 && v.Remaining != nil && *v.Remaining >= 0
}

func realmsReceipt(intent journal.Intent, raw json.RawMessage) journal.Outcome {
	var order struct {
		ID       string `json:"command_id"`
		Revision int64  `json:"expected_revision"`
		Cost     int    `json:"safe_solo_cost"`
		To       realmsHex
	}
	var reply struct {
		ID     string `json:"command_id"`
		Cost   int
		View   realmsView
		Ambush json.RawMessage
	}
	if json.Unmarshal([]byte(intent.Args), &order) != nil || json.Unmarshal(raw, &reply) != nil ||
		reply.ID == "" || reply.ID != order.ID || reply.Cost != order.Cost || !reply.View.valid() ||
		reply.View.Location.Interior != "" || reply.Ambush != nil || *reply.View.Location.Hex.At != order.To ||
		*reply.View.Location.Revision != order.Revision+1 {
		return journal.Unknown
	}
	return journal.Applied
}

// The worker rechecks both the price and the absence of followers and
// wilderness exposure atomically. Never offer an unguarded fallback.
func (v realmsView) choices(limit int) []realmsTile {
	var options []realmsTile
	for _, tile := range v.Neighbors {
		if tile.At == nil || tile.Cost <= 0 || tile.Cost > min(limit, *v.Remaining) {
			continue
		}
		if tile.At.distance(*v.Location.Hex.At) != 1 || tile.Terrain == "" {
			continue
		}
		if tile.At.distance(realmsHex{}) > 6 && !strings.HasSuffix(tile.Terrain, ", road") {
			continue
		}
		options = append(options, tile)
	}
	slices.SortStableFunc(options, func(a, b realmsTile) int { return a.Cost - b.Cost })
	return options
}

// Check the board seat again immediately before acquiring or moving.
// end_session remains available to release only the verified handle.
type realmsBoard struct {
	structured.Board
	seats Board
}

func (b realmsBoard) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	if tool == "start_session" || tool == "move_overland" {
		seat, err := b.seats.Presence(ctx, game)
		if err != nil || seat.Terminal || seat.Console {
			return link.ErrDeclined
		}
	}
	return b.Board.StructuredCall(ctx, game, tool, args, out)
}

func exploreRealms(ctx context.Context, s *session, b structured.Board, log *journal.Journal) console.Result {
	if s.opts.Create || s.opts.Resume || s.opts.Heal {
		return console.Result{Closed: true, Reason: structured.Denied}
	}
	if problem := availableRuler(ctx, s, b); problem != "" {
		return console.Result{Closed: true, Reason: problem, Problems: []string{problem}}
	}
	var view realmsView
	var chosen realmsTile
	var before int
	var revision int64
	var problem string
	stop := structured.Decision{Stop: true}
	opts := structured.Options{
		Tools: realmsTools(), Read: "get_overland", MaxSteps: 2,
		Session: &structured.Session{
			Open: "start_session", Close: "end_session", Field: "session_id",
			Args: map[string]any{"ruler_id": s.opts.Character}, Op: policy.Operation{Cost: policy.Cost{Known: true}},
			Acquire: func(raw json.RawMessage) (string, string) {
				var scope struct {
					World   string `json:"world_id"`
					Ruler   string `json:"ruler_id"`
					Session string `json:"session_id"`
				}
				if json.Unmarshal(raw, &scope) != nil || scope.World != s.opts.Game {
					return "", ""
				}
				return scope.Ruler, scope.Session
			},
		},
		Decode: func(raw json.RawMessage) (structured.State, error) {
			// get_overland is scoped exclusively by the verified session handle.
			view = realmsView{}
			if json.Unmarshal(raw, &view) != nil || !view.valid() {
				return structured.State{}, errors.New("incomplete overland view")
			}
			return structured.State{Character: s.opts.Character, Revision: *view.Location.Revision, Turns: view.Remaining}, nil
		},
		Decide: func(ctx context.Context, state structured.State) structured.Decision {
			switch {
			case state.LastTool == "move_overland":
				if *view.Location.Hex.At != *chosen.At || view.Location.Interior != "" ||
					*view.Location.Revision != revision+1 || before-*state.Turns != chosen.Cost {
					problem = structured.Invalid
					return stop
				}
				s.result.Recap = fmt.Sprintf("Explored one hex for %d movement. %d remaining.", chosen.Cost, *state.Turns)
				s.next = fmt.Sprintf("Review the map at (%d, %d) before choosing the next route.", chosen.At.Q, chosen.At.R)
			case view.Location.Interior != "":
				if s.opts.daily != nil {
					s.opts.daily.stop = true
				}
				s.result.Recap = "Stopped inside an encounter."
				s.next = "Resolve the encounter before resuming overland travel."
			case *state.Turns == 0:
				if s.opts.daily != nil {
					s.opts.daily.stop = true
				}
				s.result.Recap = "No movement left."
				s.next = "Return after the next board rollover."
			default:
				choices := view.choices(s.run.TurnsLeft())
				if d := s.opts.daily; d != nil {
					d.visited[*view.Location.Hex.At] = true
					choices = slices.DeleteFunc(choices, func(tile realmsTile) bool { return d.visited[*tile.At] })
					if len(choices) == 0 {
						d.stop = true
					}
				}
				if len(choices) == 0 {
					s.result.Recap = "No safe adjacent step within budget."
					s.next = "Inspect the map and movement allowance before traveling."
					return stop
				}
				labels := make([]string, len(choices))
				for i, tile := range choices {
					labels[i] = fmt.Sprintf("Step %d for %d movement", i+1, tile.Cost)
				}
				choice, err := s.choose(ctx, model.Turn{
					Game: s.opts.Game, Goal: "Explore one safe adjacent hex while conserving movement.",
					Stats: map[string]int{"movement": *state.Turns}, Options: labels,
				})
				i := slices.Index(labels, choice)
				if err != nil || i < 0 {
					problem = structured.Denied
					return stop
				}
				chosen, before, revision = choices[i], *state.Turns, *view.Location.Revision
				return structured.Decision{
					Tool: "move_overland",
					Args: map[string]any{"to": chosen.At, "safe_solo_cost": chosen.Cost},
					Op:   policy.Operation{Cost: policy.Cost{Known: true, Turns: chosen.Cost}},
				}
			}
			return stop
		},
	}
	result := structured.Play(ctx, realmsBoard{b, s.board}, s.run, log, opts)
	if result.Reason == structured.Completed {
		if problem != "" {
			result.Reason = problem
			result.Problems = append(result.Problems, problem)
		} else {
			s.result.Status = "finished"
		}
	}
	return jobResult(result)
}
