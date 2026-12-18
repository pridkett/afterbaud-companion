package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
)

const (
	breID        = "bre-native"
	reserveGold  = 1000
	maxPrice     = 5000
	spendingStep = 10
)

func init() { register(breID, economicYear) }

// Only realm_menu and spending have a full status sheet. Other prompts
// expose the turns remaining and, for numeric choices, the field bounds.
type realm struct {
	Realm            string
	Years            int  `json:"years_played"`
	Step             int  `json:"turn_step"`
	Left             int  `json:"turns_left"`
	Reenter          bool `json:"reenter_for_turns"`
	Gold, Bank, Food int
	Regions          map[string]int
	Price            int `json:"next_price"`
	Items            []struct {
		Item         string
		Price, Owned int
	}
}

type year struct {
	*session
	phase        string
	start, offer realm
	last         int
	receipt      string
}

func economicYear(s *session) console.Options {
	y := &year{session: s, phase: "open", last: -1}
	return console.Options{Open: policy.Operation{Cost: policy.Cost{Known: true}}, MaxSteps: 64, Decide: y.decide}
}

func (y *year) key(keys, phase string) console.Decision {
	y.phase = phase
	return console.Decision{Keys: keys, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
}

func (y *year) stop(reason string) console.Decision {
	y.result.Recap = strings.TrimSpace(y.result.Recap + " " + reason)
	return console.Decision{Stop: true}
}

func (v realm) total() int {
	n := 0
	for _, k := range []string{"coastal", "river", "agricultural", "desert", "industrial", "urban", "mountain", "technology", "waste"} {
		x, ok := v.Regions[k]
		if !ok || x < 0 || x > 2_000_000_000-n {
			return 0
		}
		n += x
	}
	return n
}

func (y *year) decide(ctx context.Context, f console.Frame) console.Decision {
	var unknown console.Decision
	v := realm{Gold: -1, Bank: -1, Food: -1, Left: -1, Years: -1, Step: -1}
	if json.Unmarshal(f.State, &v) != nil || v.Left < 0 || v.Left > 255 || v.Reenter {
		return unknown
	}
	if f.Prompt == "realm_menu" || f.Prompt == "spending" {
		if v.Realm != y.opts.Character || v.Gold < 0 || v.Gold > 2_000_000_000 ||
			v.Bank < 0 || v.Bank > 2_000_000_000 || v.Food < 0 || v.Food > 2_000_000_000 ||
			v.Years < 0 || v.Years > 2_000_000_000 || v.Step < 0 || v.Step > 20 || v.total() == 0 {
			return unknown
		}
		state := fmt.Sprintf("Years played %d, step %d, turns left %d, gold %d, bank %d, food %d, regions %d (%d agricultural). ", v.Years, v.Step, v.Left, v.Gold, v.Bank, v.Food, v.total(), v.Regions["agricultural"])
		y.result.Recap = state + y.receipt
		if err := y.book.Record(notebook.Update{State: state}); err != nil {
			return y.stop("Notebook unavailable.")
		}
	}
	if y.phase == "open" {
		if f.Prompt != "realm_menu" {
			return unknown
		}
		if d := y.opts.daily; d != nil {
			if saved, ok := d.saved["turns_left"]; ok && d.completed == 0 && saved != v.Left {
				y.result.Recap += "Saved turn count differs from live menu. "
			}
			if v.Left == 0 {
				d.stop = true
				y.result.Status = "finished"
				return console.Decision{Stop: true, Turns: &v.Left}
			}
		}
		if v.Left == 0 {
			return y.stop("No turns left.")
		}
		if y.opts.Resume && v.Step != spendingStep {
			return y.stop("No saved spending phase.")
		}
		if !y.opts.Resume && v.Step != 0 {
			return y.stop("Inspect the unfinished year before resuming.")
		}
		y.start = v
		return y.key("4", "news")
	}
	if y.phase == "scores" {
		if v.Left != y.start.Left-1 {
			return unknown
		}
		if f.Prompt == "pause" {
			return y.key("\n", "scores")
		}
		if f.Prompt != "realm_menu" || v.Years != y.start.Years+1 || v.Step != 0 {
			return unknown
		}
		if err := y.book.Record(notebook.Update{Confirmed: fmt.Sprintf("Completed year %d. %s", v.Years, y.receipt)}); err != nil {
			return y.stop("Notebook unavailable.")
		}
		y.next = "Review the new balances before another year."
		y.result.Status = "finished"
		return console.Decision{Stop: true, Turns: &v.Left}
	}
	if y.phase == "finish" && f.Prompt == "continue_turn" && v.Left == y.start.Left-1 {
		return y.key("n", "scores")
	}
	if v.Left != y.start.Left {
		return unknown
	}
	switch y.phase {
	case "news":
		switch f.Prompt {
		case "continue_text":
			return y.key("y", "news")
		case "pause":
			return y.key("\n", "read")
		}
	case "read":
		if f.Prompt != "realm_menu" || v.Step != y.start.Step || v.Years != y.start.Years ||
			v.Gold != y.start.Gold || v.Bank != y.start.Bank || v.Food != y.start.Food ||
			!maps.Equal(v.Regions, y.start.Regions) {
			return unknown
		}
		d := y.key("1", "production")
		d.Op.Cost.Turns = 1
		return d
	case "production":
		if f.Prompt != "spending" && !y.opts.Resume {
			return y.production(f)
		}
		if f.Prompt != "spending" || v.Step != spendingStep || v.Years != y.start.Years {
			return unknown
		}
		return y.plan(ctx, v)
	case "terrain":
		if f.Prompt == "buy_region_type" {
			return y.key("A", "quantity")
		}
	case "quantity":
		if f.Prompt != "buy_agricultural" || f.Max == nil || *f.Max < 1 || f.Default == nil || *f.Default != 0 {
			return unknown
		}
		d := y.key("1\n", "purchased")
		d.Op.Action |= policy.Purchase
		d.Op.Cost.Resources = map[string]int{"gold": y.offer.Price}
		return d
	case "purchased", "verify":
		if y.phase == "purchased" && f.Prompt == "buy_region_type" {
			return y.key("\n", "verify")
		}
		before := y.offer
		expected := maps.Clone(before.Regions)
		expected["agricultural"]++
		if f.Prompt != "spending" || v.Step != spendingStep || v.Years != before.Years ||
			v.Gold != before.Gold-before.Price || v.Bank != before.Bank || v.Food != before.Food ||
			!maps.Equal(v.Regions, expected) {
			return unknown
		}
		y.receipt = fmt.Sprintf("Bought one agricultural region for %d gold.", before.Price)
		y.result.Recap += y.receipt
		if err := y.book.Record(notebook.Update{Confirmed: y.receipt}); err != nil {
			return y.stop("Notebook unavailable.")
		}
		return y.finish()
	case "finish":
		if y.forward(f.Prompt, []string{"attack_menu", "trading", "messages"}) {
			if f.Prompt == "messages" {
				return y.key("n", "finish")
			}
			return y.key("0", "finish")
		}
	}
	return unknown
}

// Preferences can skip prompts. Never go backwards, repeat a payment,
// accept a shortage or answer an unsolicited proposal.
func (y *year) forward(prompt string, order []string) bool {
	next := slices.Index(order, prompt)
	if next <= y.last {
		return false
	}
	y.last = next
	return true
}

func (y *year) production(f console.Frame) console.Decision {
	order := []string{
		"buy_lottery_ticket", "pause", "diplomacy_menu", "change_production",
		"production_pause", "visit_bank", "pay_military", "pay_regions", "pay_sdi",
		"pay_waste", "pay_support", "pay_morale", "pay_taxes", "upkeep_pause",
		"food_market", "feed_people", "feed_military", "covert_operations", "bank",
	}
	if !y.forward(f.Prompt, order) {
		return console.Decision{}
	}
	switch f.Prompt {
	case "buy_lottery_ticket", "change_production", "visit_bank":
		return y.key("n", "production")
	case "diplomacy_menu", "food_market", "covert_operations", "bank":
		return y.key("0", "production")
	case "pause", "production_pause", "upkeep_pause":
	default:
		if f.Default == nil || f.Required == nil || f.Max == nil || *f.Required < 0 || *f.Default != *f.Required || *f.Required > *f.Max {
			return y.stop("Inspect upkeep or feeding before continuing.")
		}
	}
	return y.key("\n", "production")
}

func (y *year) plan(ctx context.Context, v realm) console.Decision {
	if y.opts.Resume {
		if v.Gold != y.start.Gold || v.Bank != y.start.Bank || v.Food != y.start.Food || !maps.Equal(v.Regions, y.start.Regions) {
			return console.Decision{}
		}
		y.receipt = "Resumed spending without buying."
		return y.finish()
	}
	if !y.opts.BuyRegion || v.Price > maxPrice || v.Gold-reserveGold < v.Price {
		y.receipt = "No purchase."
		return y.finish()
	}
	if v.Price <= 0 || len(v.Items) < 6 || v.Items[5].Item != "Regions" || v.Items[5].Price != v.Price || v.Items[5].Owned != v.total() {
		return console.Decision{}
	}
	options := []string{"buy one agricultural region", "save gold"}
	choice, err := y.choose(ctx, model.Turn{
		Game: breID, Goal: "Improve food production while keeping a gold reserve.",
		Stats: map[string]int{"gold": v.Gold, "food": v.Food, "regions": v.total(),
			"agricultural": v.Regions["agricultural"], "price": v.Price, "reserve": reserveGold},
		Options: options,
	})
	if err != nil {
		return y.stop("Planning unavailable. Spending saved.")
	}
	if choice == options[1] {
		y.receipt = "No purchase."
		return y.finish()
	}
	y.offer = v
	// Only the discretionary balance is available to the purchase policy.
	y.resources = map[string]int{"gold": v.Gold - reserveGold}
	return y.key("6", "terrain")
}

func (y *year) finish() console.Decision {
	y.last = -1
	return y.key("0", "finish")
}
