package shift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

func init() {
	registerJob("tradewars-go", tradeWars)
	RegisterSolo("tradewars-go", TradeWarsSupported)
}

type TradeOptions struct {
	Enabled                                                         bool
	Ship                                                            string
	To, SellAt, Commodity, Quantity, MaxPrice, MinPrice, Cash, Fuel int
}

func (o Options) validateTrade() error {
	t := o.Trade
	if o.daily != nil {
		if t.Enabled || strings.TrimSpace(t.Ship) == "" {
			return errors.New("daily trade survey requires an existing ship")
		}
		return nil
	}
	if !t.Enabled || t.To < 1 || t.SellAt < 0 || t.SellAt == t.To || strings.TrimSpace(t.Ship) == "" || o.Resume || o.Heal {
		return errors.New("use -trade -ship NAME -to SECTOR and optionally -sell-at OTHER_SECTOR, without -resume or -heal")
	}
	if t.Commodity < 0 || t.Commodity > 2 || t.Quantity < 1 || t.Quantity > 1000 || t.MinPrice < 1 || t.MaxPrice < 1 || t.MaxPrice > 999999 || t.MinPrice > 999999 || t.Cash < 0 || t.Fuel < 0 {
		return errors.New("use commodity 0–2, quantity 1–1000, unit prices 1–999999 and nonnegative reserves")
	}
	if o.Create {
		for _, name := range []string{o.Character, t.Ship} {
			if strings.TrimSpace(name) != name || len(name) > 30 || strings.IndexFunc(name, func(r rune) bool { return r < ' ' || r > '~' }) >= 0 {
				return errors.New("registration names must be 1–30 printable ASCII characters without outer spaces")
			}
		}
	}
	return nil
}

// The game's lease is authoritative. Also yield between orders if a human
// has opened the terminal but hasn't entered the trader yet.
type tradeBoard struct {
	structured.Board
	session *session
}

func (b tradeBoard) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	seats, err := b.session.board.Presence(ctx, game)
	if err != nil || seats.Console || seats.Terminal {
		return link.ErrDeclined
	}
	return b.Board.StructuredCall(ctx, game, tool, args, out)
}

func tradeWars(ctx context.Context, s *session, b structured.Board, log *journal.Journal) console.Result {
	if s.opts.Create && !TradeWarsSupported(b, s.opts.Game) {
		return console.Result{Closed: true, Reason: structured.Unsupported, Problems: []string{structured.Unsupported}}
	}
	var registration console.Result
	if s.opts.Create {
		op := policy.Operation{Action: policy.Register, Cost: policy.Cost{Known: true}}
		prompts := []string{"trade_wars_2002", "trader_alias", "name_your_merchant_cruiser", "name_your_home_planet"}
		keys := []string{"T", s.opts.Character + "\n", s.opts.Trade.Ship + "\n", "\n"}
		ready := false
		registration = console.Play(ctx, s.board, s.run, log, console.Options{RegisterOnly: true, Open: op, MaxSteps: 4, Decide: func(_ context.Context, f console.Frame) console.Decision {
			if f.Step == 3 && f.Prompt == "command" || f.Step == 4 && f.Prompt == "planet_command" {
				ready = true
				return console.Decision{Stop: true}
			}
			if f.Step >= len(prompts) || prompts[f.Step] != f.Prompt {
				return console.Decision{}
			}
			return console.Decision{Keys: keys[f.Step], Op: op}
		}})
		if !ready || registration.Reason != console.Completed || !registration.Closed || registration.Pending {
			return registration
		}
	}
	seats, err := s.board.Presence(ctx, s.opts.Game)
	if err != nil || seats.Terminal || seats.Console {
		return console.Result{Reason: console.Busy, Problems: []string{console.Busy}, Steps: registration.Steps, Closed: true}
	}
	r := &route{session: s, TradeOptions: s.opts.Trade}
	result := jobResult(structured.Play(ctx, tradeBoard{b, s}, s.run, log, structured.Options{
		Tools: r.tools(), Read: "get_ship", Decode: r.decode, Decide: r.decide, MaxSteps: 32,
	}))
	result.Steps += registration.Steps
	return result
}

type manifest struct {
	Alias, Ship, Revision  string
	ID                     int  `json:"ship_id"`
	Scanner                bool `json:"holographic_scanner"`
	Landed                 int  `json:"landed_planet"`
	Free                   int  `json:"free_holds"`
	Sector, Turns, Credits int
	Cargo                  []int
	Recovery               string `json:"recovery_until"`
	Port                   *struct {
		Commodity *int
		Action    string
		Max       int
		Fills     []order
	}
}

type order struct {
	Commodity int    `json:"commodity"`
	Quantity  int    `json:"quantity"`
	Credits   int    `json:"credits"`
	Action    string `json:"action"`
}

type course struct {
	Origin, Destination, Turns int
	Hops                       []int
}

type sectorView struct {
	Sector  int
	Warps   []int
	Blocked bool `json:"blocked_by_fighters"`
	Debris  int  `json:"nav_hazard_percent"`
	Photon  int  `json:"photon_seconds"`
	Market  *struct {
		Directions string `json:"port_directions"`
		Available  []int
	}
}

type route struct {
	*session
	TradeOptions
	id, used int
	plan     course
	exits    []int
	verb     string
	before   manifest
	quote    order
	history  string
}

func (r *route) decode(raw json.RawMessage) (structured.State, error) {
	p := manifest{Turns: -1, Credits: -1, Free: -1, Landed: -1}
	if json.Unmarshal(raw, &p) != nil || p.Turns < 0 || strings.TrimSpace(p.Revision) == "" || p.Ship != r.Ship || p.ID < 1 || r.id != 0 && r.id != p.ID || p.Sector < 1 || p.Recovery != "" || p.Credits < 0 || p.Free < 0 || p.Landed < 0 || len(p.Cargo) != 3 || slices.Min(p.Cargo) < 0 {
		return structured.State{}, errors.New("invalid trader or ship")
	}
	r.id = p.ID
	return structured.State{Character: p.Alias, Revision: p.Revision, Turns: &p.Turns}, nil
}

func (r *route) tools() map[string]structured.Tool {
	type fields = map[string]string
	write := func(f fields) structured.Tool {
		f["action_id"], f["expected_revision"] = "string", "string"
		return structured.Tool{Kind: structured.Write, Fields: f, ID: "action_id", ReplayFor: 7 * 24 * time.Hour, Ack: r.ack}
	}
	scan := write(fields{})
	scan.Kind = structured.Paid
	return map[string]structured.Tool{
		"get_ship":                  {Kind: structured.Free},
		"scan_sector":               {Kind: structured.Free, Fields: fields{"compact": "boolean"}},
		"plot_course":               {Kind: structured.Free, Fields: fields{"sector": "integer", "from": "integer"}},
		"lift_off":                  write(fields{}),
		"scan_adjacent_holographic": scan,
		"autopilot":                 write(fields{"sector": "integer", "compact": "boolean"}),
		"dock_at_port":              write(fields{"commodities": "array"}),
		"quote_port_trade":          write(fields{"commodity": "integer", "quantity": "integer"}),
		"trade_at_port":             write(fields{"sector": "integer", "fills": "array", "compact": "boolean"}),
		"leave_port":                write(fields{}),
	}
}

// Validate the original full receipt on a normal response and on exact
// replay. A changed stock receipt with no fill is a completed attempt.
func (r *route) ack(in journal.Intent, raw json.RawMessage) journal.Outcome {
	state, err := r.decode(raw)
	if err != nil || state.Character != r.opts.Character || state.Revision == "" {
		return journal.Unknown
	}
	var result struct {
		Trades []order
		Flight json.RawMessage
	}
	if json.Unmarshal(raw, &result) != nil {
		return journal.Unknown
	}
	if in.Tool == "autopilot" && len(result.Flight) == 0 {
		return journal.Unknown
	}
	if in.Tool == "trade_at_port" {
		var p manifest
		_ = json.Unmarshal(raw, &p)
		if len(result.Trades) == 0 {
			if p.Credits != r.before.Credits || !slices.Equal(p.Cargo, r.before.Cargo) {
				return journal.Unknown
			}
		} else {
			q := r.quote
			sign := 1
			if q.Action == "sell" {
				sign = -1
			}
			if len(result.Trades) != 1 || result.Trades[0] != q || p.Credits != r.before.Credits-sign*q.Credits || p.Cargo[q.Commodity] != r.before.Cargo[q.Commodity]+sign*q.Quantity {
				return journal.Unknown
			}
		}
	}
	return journal.Applied
}

func (r *route) stop(reason string) structured.Decision {
	r.result.Recap += " " + reason
	r.next = fmt.Sprintf("Check sector %d and remaining reserves before another order.", r.To)
	return structured.Decision{Stop: true}
}

func (r *route) action(tool string, args map[string]any, turns int) structured.Decision {
	return structured.Decision{Tool: tool, Args: args, Op: policy.Operation{Cost: policy.Cost{Known: true, Turns: turns}}}
}

func (r *route) decide(ctx context.Context, v structured.State) structured.Decision {
	var p manifest
	_ = json.Unmarshal(v.Data, &p)
	balance := fmt.Sprintf("Sector %d, %d turns, %d credits, cargo %v.", p.Sector, p.Turns, p.Credits, p.Cargo)
	r.result.Recap = r.history + balance
	r.result.Status = "paused"
	if r.book.Record(notebook.Update{State: balance}) != nil {
		return r.stop("Notebook unavailable.")
	}
	if v.LastTool != "autopilot" && (p.Credits < r.Cash || p.Cargo[0] < r.Fuel) {
		return r.stop("Below reserve.")
	}
	if v.Stale {
		// Re-evaluate a changed offer only within our own negotiation with
		// unchanged resources. Never follow a changed position or repeat a fill.
		if p.Port == nil || r.before.Port == nil || len(r.before.Port.Fills) != 1 || p.Sector != r.before.Sector || p.Turns != r.before.Turns || p.Credits != r.before.Credits || !slices.Equal(p.Cargo, r.before.Cargo) || len(p.Port.Fills) != 1 {
			return r.stop("Ship state changed.")
		}
		return r.offer(ctx, p)
	}
	if v.LastTool != "" && v.LastTool != "scan_sector" && v.LastTool != "plot_course" {
		var receipt manifest
		if json.Unmarshal(v.Last, &receipt) != nil || !reflect.DeepEqual(receipt, p) {
			return r.stop("Receipt and ship differ.")
		}
		r.used += max(0, r.before.Turns-p.Turns)
	}
	r.before = p
	if r.opts.daily != nil && v.LastTool == "" && (p.Turns == 0 || !p.Scanner) {
		r.opts.daily.stop = true
		r.result.Status = "finished"
		return r.stop("No turns or no holographic scanner for safe travel.")
	}
	switch v.LastTool {
	case "":
		if p.Port != nil {
			return r.stop("Existing negotiation.")
		}
		if p.Landed != 0 {
			return r.action("lift_off", nil, 0)
		}
	case "lift_off":
		if p.Landed != 0 {
			return r.stop("Still landed.")
		}
	case "scan_sector":
		if r.opts.daily != nil {
			return r.explore(ctx, p, v.Last)
		}
		return r.inspect(p, v.Last)
	case "plot_course":
		return r.plot(p, v.Last)
	case "scan_adjacent_holographic":
		var report struct {
			Scan []struct {
				Sector int
				Danger *bool
			}
		}
		if json.Unmarshal(v.Last, &report) == nil {
			for _, c := range report.Scan {
				if c.Sector == r.plan.Hops[0] && c.Danger != nil && !*c.Danger {
					return r.fly(p)
				}
			}
		}
		return r.stop("Next hop unsafe or unconfirmed.")
	case "autopilot":
		var a struct {
			Flight struct {
				Destination int
				Visited     []int
				Spent       int `json:"turns_spent"`
				Stop        string
			}
			Arrival sectorView
		}
		if json.Unmarshal(v.Last, &a) != nil {
			return r.stop("Flight unconfirmed.")
		}
		f := a.Flight
		r.history += fmt.Sprintf("Visited %v in %d turns. ", f.Visited, f.Spent)
		r.result.Recap = r.history + balance
		if p.Credits < r.Cash || p.Cargo[0] < r.Fuel || f.Stop != "arrived" || f.Destination != r.To || !slices.Equal(f.Visited, r.plan.Hops) || f.Spent != r.plan.Turns || p.Sector != r.To || a.Arrival.Sector != p.Sector || !a.Arrival.safe() {
			return r.stop("Autopilot interrupted. Inspect the ship before flying again.")
		}
		if r.opts.daily != nil {
			r.result.Status = "finished"
			return r.stop("Surveyed a new sector.")
		}
	case "dock_at_port":
		if p.Port == nil || p.Port.Commodity == nil || *p.Port.Commodity != r.Commodity || p.Port.Action != r.verb || p.Port.Max < r.Quantity {
			return r.leave(p)
		}
		return r.action("quote_port_trade", map[string]any{"commodity": r.Commodity, "quantity": r.Quantity}, 0)
	case "quote_port_trade":
		return r.offer(ctx, p)
	case "leave_port":
		return r.stop("Declined the offer.")
	case "trade_at_port":
		var result struct{ Trades []order }
		if json.Unmarshal(v.Last, &result) != nil || len(result.Trades) != 1 || p.Port != nil {
			return r.stop("No confirmed fill.")
		}
		q := r.quote
		r.history += fmt.Sprintf("Sector %d %s %d units of commodity %d for %d credits. ", p.Sector, q.Action, q.Quantity, q.Commodity, q.Credits)
		r.result.Recap = r.history + balance
		if r.SellAt == 0 {
			r.result.Status = "finished"
			r.next = "Check prices and chart a return route before the next trade."
			return structured.Decision{Stop: true}
		}
		r.To, r.SellAt, r.verb = r.SellAt, 0, "sell"
		r.MinPrice = max(r.MinPrice, (q.Credits+r.Quantity-1)/r.Quantity)
	}
	return r.action("scan_sector", map[string]any{"compact": true}, 0)
}

func (s sectorView) safe() bool { return !s.Blocked && s.Debris == 0 && s.Photon == 0 }

func (r *route) inspect(p manifest, raw json.RawMessage) structured.Decision {
	var here sectorView
	if json.Unmarshal(raw, &here) != nil || here.Sector != p.Sector || !here.safe() {
		return r.stop("Local hazard or incomplete scan.")
	}
	if p.Sector != r.To {
		r.exits = here.Warps
		return r.action("plot_course", map[string]any{"sector": r.To}, 0)
	}
	m, i := here.Market, r.Commodity
	if m == nil || len(m.Directions) != 3 || len(m.Available) != 3 || m.Available[i] < r.Quantity {
		return r.stop("No matching market.")
	}
	switch m.Directions[i] {
	case 'S':
		if r.verb == "sell" || p.Free < r.Quantity {
			return r.stop("Cannot buy here.")
		}
		r.verb = "buy"
	case 'B':
		qty := p.Cargo[i]
		if i == 0 {
			qty -= r.Fuel
		}
		if r.SellAt != 0 || qty < r.Quantity {
			return r.stop("Cannot sell here.")
		}
		r.verb = "sell"
	default:
		return r.stop("Unknown market.")
	}
	if min(p.Turns, r.opts.Turns-r.used) < 1 {
		return r.stop("Insufficient turns to dock.")
	}
	return r.action("dock_at_port", map[string]any{"commodities": []int{i}}, 1)
}

func (r *route) plot(p manifest, raw json.RawMessage) structured.Decision {
	var plan course
	if json.Unmarshal(raw, &plan) != nil || plan.Origin != p.Sector || plan.Destination != r.To || len(plan.Hops) == 0 || plan.Hops[len(plan.Hops)-1] != r.To || !slices.Contains(r.exits, plan.Hops[0]) || slices.Min(plan.Hops) < 1 || plan.Turns < len(plan.Hops) || plan.Turns > 480 {
		return r.stop("Course unavailable.")
	}
	r.plan = plan
	turns := plan.Turns
	if r.opts.daily == nil {
		turns++
	} else if len(plan.Hops) != 1 {
		return r.stop("Not an adjacent sector.")
	}
	if p.Scanner {
		turns++
	}
	if turns > min(p.Turns, r.opts.Turns-r.used) {
		return r.stop("Insufficient turns for scan, flight and docking.")
	}
	if p.Scanner {
		return r.action("scan_adjacent_holographic", nil, 1)
	}
	return r.fly(p)
}

func (r *route) fly(p manifest) structured.Decision {
	if p.Sector != r.plan.Origin || min(p.Turns, r.opts.Turns-r.used) < r.plan.Turns || r.opts.daily == nil && min(p.Turns, r.opts.Turns-r.used) == r.plan.Turns {
		return r.stop("Flight budget changed.")
	}
	return r.action("autopilot", map[string]any{"sector": r.To}, r.plan.Turns)
}

func (r *route) leave(p manifest) structured.Decision {
	if p.Port == nil {
		return r.stop("Port closed.")
	}
	return r.action("leave_port", nil, 0)
}

func (r *route) offer(ctx context.Context, p manifest) structured.Decision {
	if p.Port == nil || len(p.Port.Fills) != 1 {
		return r.stop("Offer unavailable.")
	}
	q := p.Port.Fills[0]
	if q.Quantity != r.Quantity || q.Action != r.verb || q.Commodity != r.Commodity || q.Credits < 1 || p.Sector != r.To {
		return r.stop("Unexpected offer.")
	}
	if q.Action == "buy" && (q.Credits > p.Credits-r.Cash || q.Credits > r.MaxPrice*r.Quantity) || q.Action == "sell" && (q.Credits < r.MinPrice*r.Quantity || r.Commodity == 0 && p.Cargo[0]-q.Quantity < r.Fuel) {
		return r.leave(p)
	}
	choice, err := r.choose(ctx, model.Turn{Game: r.opts.Game, Goal: "Consider a single port offer.", Stats: map[string]int{"commodity": q.Commodity, "quantity": q.Quantity, "total": q.Credits, "credits": p.Credits, "reserve": r.Cash}, Options: []string{q.Action, "decline"}})
	if err != nil || choice != q.Action {
		return r.leave(p)
	}
	r.before, r.quote = p, q
	r.resources = map[string]int{"credits": p.Credits - r.Cash, "fuel": p.Cargo[0] - r.Fuel}
	d := r.action("trade_at_port", map[string]any{"sector": p.Sector, "fills": []order{q}}, 0)
	d.Op.Action = policy.Purchase
	if q.Action == "buy" {
		d.Op.Cost.Resources = map[string]int{"credits": q.Credits}
	} else if q.Commodity == 0 {
		d.Op.Cost.Resources = map[string]int{"fuel": q.Quantity}
	}
	return d
}

// TradeWarsSupported checks the tools required by an existing trader.
// The additional first-call console guards are checked only on -create.
func TradeWarsSupported(b interface {
	GameSchema(string, string) json.RawMessage
}, game string) bool {
	for name, tool := range (&route{}).tools() {
		if !structured.Supported(b.GameSchema(game, name), tool) {
			return false
		}
	}
	return true
}

// Daily surveys never dock or order commodities. Use only unvisited
// adjacent exits and require the normal fresh holographic danger check.
func (r *route) explore(ctx context.Context, p manifest, raw json.RawMessage) structured.Decision {
	d := r.opts.daily
	var here sectorView
	if json.Unmarshal(raw, &here) != nil || here.Sector != p.Sector || !here.safe() {
		return r.stop("Local hazard or incomplete scan.")
	}
	d.sectors[p.Sector] = true
	var exits []int
	var labels []string
	for _, sector := range here.Warps {
		if sector <= 0 || d.sectors[sector] || slices.Contains(exits, sector) {
			continue
		}
		exits = append(exits, sector)
		labels = append(labels, fmt.Sprintf("Survey exit %d", len(exits)))
	}
	if len(exits) == 0 || min(p.Turns, r.run.TurnsLeft()) < 2 {
		d.stop = true
		r.result.Status = "finished"
		return r.stop("No new adjacent route within budget.")
	}
	choice, err := r.choose(ctx, model.Turn{Game: r.opts.Game, Goal: "Survey a new adjacent sector after checking for danger.", Stats: map[string]int{"turns": p.Turns}, Options: labels})
	i := slices.Index(labels, choice)
	if err != nil || i < 0 {
		return r.stop("No route selected.")
	}
	r.exits, r.To = exits, exits[i]
	return r.action("plot_course", map[string]any{"sector": r.To}, 0)
}
