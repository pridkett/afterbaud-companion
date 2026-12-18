package shift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

const planetsID = "kitty-planets"

func init() {
	registerJob(planetsID, surveyPlanets)
	RegisterSolo(planetsID, planetsSupported)
}

var planetsTools = map[string]structured.Tool{
	"report": {Kind: structured.Free, Fields: map[string]string{"offset": "integer"}},
	"draft_hold": {Kind: structured.Write, ID: "action_id", ReplayFor: 10 * time.Second, Ack: holdReceipt,
		Fields: map[string]string{"action_id": "string", "expected_revision": "string", "ship": "integer"}},
}

func planetsSupported(b Schemas, game string) bool {
	if game != planetsID {
		return false
	}
	for name, tool := range planetsTools {
		raw := b.GameSchema(game, name)
		var schema struct{ Required []string }
		if !structured.Supported(raw, tool) || json.Unmarshal(raw, &schema) != nil {
			return false
		}
		for field := range tool.Fields {
			if slices.Contains(schema.Required, field) != (name == "draft_hold") {
				return false
			}
		}
	}
	return true
}

type captainReport struct {
	Season, Turn, Seat int
	Revision           string
	Paused             *bool
	Winner             *int
	Clock              struct{ Deadline *int64 }
	Scores             []struct {
		Seat                 int
		Name                 string
		Bot, Ready, Defeated *bool
		Worlds, Fleet        *int
	}
	Ships  []struct{ ID, Owner int }
	Orders json.RawMessage // null means an empty draft, omission is unknown
}

func nextDraft(revision string) string {
	i := strings.LastIndexByte(revision, '-') + 1
	n, err := strconv.Atoi(revision[i:])
	if i == 0 || err != nil || n < 0 || n == math.MaxInt || strconv.Itoa(n) != revision[i:] {
		return ""
	}
	return revision[:i] + strconv.Itoa(n+1)
}

func (r captainReport) captain() string {
	if r.Season < 1 || r.Turn < 1 || r.Seat < 1 || r.Seat > len(r.Scores) || len(r.Scores) > 11 ||
		r.Winner == nil || r.Paused == nil || r.Clock.Deadline == nil || *r.Clock.Deadline < 0 ||
		!strings.HasPrefix(r.Revision, fmt.Sprintf("%d-%d-%d-", r.Season, r.Turn, r.Seat)) ||
		strings.Count(r.Revision, "-") != 3 || nextDraft(r.Revision) == "" {
		return ""
	}
	for i, score := range r.Scores {
		if score.Seat != i+1 {
			return ""
		}
	}
	c := r.Scores[r.Seat-1]
	if c.Bot == nil || *c.Bot || c.Ready == nil || c.Defeated == nil || c.Worlds == nil || *c.Worlds < 0 || c.Fleet == nil || *c.Fleet < 0 {
		return ""
	}
	return c.Name
}

func (r captainReport) eligible(ship int) bool {
	c := r.Scores[r.Seat-1]
	if *r.Paused || *r.Winner != 0 || *c.Ready || *c.Defeated ||
		(*r.Clock.Deadline > 0 && time.Now().Unix() >= *r.Clock.Deadline) || len(r.Ships) > 25 || *c.Fleet == 0 {
		return false
	}
	found := false
	for _, s := range r.Ships {
		if s.ID == ship {
			if found || s.Owner != r.Seat {
				return false
			}
			found = true
		}
	}
	return found
}

type holdOrder struct {
	Kind string
	Ship int
}

type holdRequest struct {
	ID     string `json:"action_id"`
	Before string `json:"expected_revision"`
	Ship   int
}

func holdReceipt(in journal.Intent, raw json.RawMessage) journal.Outcome {
	var req holdRequest
	var reply struct {
		ID       string `json:"action_id"`
		Ship     int
		Revision string
	}
	if json.Unmarshal([]byte(in.Args), &req) == nil && json.Unmarshal(raw, &reply) == nil &&
		req.ID != "" && req.ID == reply.ID && req.Ship > 0 && req.Ship == reply.Ship &&
		reply.Revision != "" && reply.Revision == nextDraft(req.Before) {
		return journal.Applied
	}
	return journal.Unknown
}

// Pausing or changing the host clock need not advance a private revision.
// Check the latest report and private presence even on a transport retry.
type planetsBoard struct {
	structured.Board
	seats      Board
	view       captainReport
	orders     []holdOrder
	sent, busy bool
}

func (b *planetsBoard) decode(raw json.RawMessage) (structured.State, error) {
	b.view = captainReport{}
	b.orders = nil
	if json.Unmarshal(raw, &b.view) != nil || json.Unmarshal(b.view.Orders, &b.orders) != nil || len(b.orders) > 25 {
		return structured.State{}, errors.New("invalid captain report")
	}
	return structured.State{Character: b.view.captain(), Revision: b.view.Revision}, nil
}

func (b *planetsBoard) held(ship int, after string) bool {
	return b.view.Revision == after && len(b.orders) == 1 && b.orders[0] == (holdOrder{"hold", ship})
}

func (b *planetsBoard) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	seat, err := b.seats.Presence(ctx, game)
	if err != nil || seat.Terminal || seat.Console {
		b.busy = seat.Terminal || seat.Console
		return link.ErrDeclined
	}
	if tool == "draft_hold" {
		var req holdRequest
		if json.Unmarshal(args, &req) != nil || !b.view.eligible(req.Ship) {
			return link.ErrDeclined
		}
		if b.view.Revision != req.Before || len(b.orders) != 0 {
			if !b.sent || !b.held(req.Ship, nextDraft(req.Before)) {
				return link.ErrDeclined
			}
		}
		b.sent = true
	}
	return b.Board.StructuredCall(ctx, game, tool, args, out)
}

func surveyPlanets(ctx context.Context, s *session, board structured.Board, log *journal.Journal) console.Result {
	b := &planetsBoard{Board: board, seats: s.board}
	ship := s.opts.HoldShip
	var after string
	var acknowledged bool
	result := structured.Play(ctx, b, s.run, log, structured.Options{
		Tools: planetsTools, Read: "report", Decode: b.decode, MaxSteps: 1,
		Decide: func(_ context.Context, state structured.State) structured.Decision {
			stop := structured.Decision{Stop: true}
			if state.Stale || state.LastTool != "" {
				acknowledged = state.LastTool == "draft_hold"
				return stop
			}
			v := b.view
			c := v.Scores[v.Seat-1]
			s.result.Recap = fmt.Sprintf("Season %d, turn %d. %d worlds, %d ships.", v.Season, v.Turn, *c.Worlds, *c.Fleet)
			if ship == 0 {
				s.next = "Review the fleet and orders before submitting in Kitty Planets."
				return stop
			}
			if len(b.orders) != 0 || !v.eligible(ship) {
				return stop
			}
			after = nextDraft(v.Revision)
			return structured.Decision{Tool: "draft_hold", Args: map[string]any{"ship": ship}, Op: policy.Operation{Cost: policy.Cost{Known: true}}}
		},
	})
	if b.busy && !result.Pending {
		result.Reason, result.Problems = console.Busy, []string{console.Busy}
	} else if result.Reason == structured.Invalid {
		s.result.Recap += " Check your existing captain name and the worker report revision."
	} else if result.Reason == structured.Completed {
		switch {
		case ship == 0:
			s.result.Status = "finished"
		case acknowledged && b.held(ship, after) && b.view.eligible(ship):
			s.result.Status = "finished"
			s.result.Recap += fmt.Sprintf(" Drafted hold for ship %d. No submission.", ship)
			s.next = "Review the hold in Kitty Planets before submitting."
		case acknowledged:
			s.result.Recap += " Hold acknowledged. Check the changed report before continuing."
			result.Reason, result.Problems = structured.Invalid, []string{structured.Invalid}
		default:
			s.result.Recap += " Check the active turn, empty draft and owned ship on the first page."
			result.Reason = structured.Denied
		}
	}
	return jobResult(result)
}
