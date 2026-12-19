package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/policy"
)

func init() { register("sre", solarRealms) }

// CharacterKey mirrors the terminal invitation. Quote each component so
// a separator in an empire or galaxy name cannot alias a different pair.
func CharacterKey(galaxy, character string) string {
	if galaxy == "" || character == "" {
		return character
	}
	return fmt.Sprintf("%q / %q", galaxy, character)
}

type sreView struct {
	Galaxy, Empire, Label              string
	Phase, Credits, Planets, Available *int
	Net                                *int  `json:"net_colonized"`
	Turns                              *int  `json:"new_turns"`
	Progress                           *bool `json:"turn_in_progress"`
	Rows                               []sreRow
}

type sreRow struct {
	Key, Label   string
	Price, Owned *int
}

func (v sreView) row(key, label string) *sreRow {
	var found *sreRow
	for i, r := range v.Rows {
		if r.Key == key {
			if found != nil || r.Label != label {
				return nil
			}
			found = &v.Rows[i]
		}
	}
	return found
}

type colonization struct {
	*session
	expect                  string
	credits, planets, price int
	turns                   *int
}

func solarRealms(s *session) console.Options {
	c := &colonization{session: s, expect: "system_menu"}
	return console.Options{Open: policy.Operation{Cost: policy.Cost{Known: true}}, MaxSteps: 64, Decide: c.decide}
}

func (c *colonization) finish(summary string) console.Decision {
	c.result.Status = "finished"
	c.result.Recap += " " + summary
	c.next = "Check the empire before continuing the turn."
	return console.Decision{Stop: true, Turns: c.turns}
}

func (c *colonization) decide(ctx context.Context, f console.Frame) console.Decision {
	var unexpected console.Decision
	key := func(keys, next string) console.Decision {
		c.expect = next
		return console.Decision{Keys: keys, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
	}
	if f.Prompt == "pause" {
		return key("\n", c.expect)
	}
	if c.expect == "daily" {
		return c.dailyTurn(ctx, f)
	}
	var v sreView
	if json.Unmarshal(f.State, &v) != nil || v.Galaxy != c.opts.Galaxy {
		c.result.Recap = "Galaxy not verified."
		return unexpected
	}
	if c.expect == "system_menu" && f.Prompt == c.expect && v.row("2", "Visit the Galaxy") != nil {
		return key("2", "galaxy_menu")
	}
	if v.Empire != c.opts.Character {
		c.result.Recap = "Empire not verified."
		return unexpected
	}
	if v.Credits == nil || *v.Credits < 0 || v.Planets == nil || *v.Planets < 1 || *v.Planets > 30000 ||
		v.Phase == nil || *v.Phase < 0 || *v.Phase > 21 || v.Net == nil {
		return unexpected
	}
	if c.expect == "galaxy_menu" && f.Prompt == c.expect {
		if v.Turns == nil || *v.Turns < 0 || *v.Turns > 32767 || v.Progress == nil || *v.Progress != (*v.Phase > 0) || v.row("4", "Play SRE!") == nil {
			return unexpected
		}
		c.credits, c.planets, c.turns = *v.Credits, *v.Planets, v.Turns
		c.result.Recap = fmt.Sprintf("Phase %d, %d credits, %d planets, net colonized %d.", *v.Phase, c.credits, c.planets, *v.Net)
		if d := c.opts.daily; d != nil {
			if *v.Phase != 0 {
				c.result.Recap += " Inspect the unfinished year first."
				return console.Decision{Stop: true, Turns: c.turns}
			}
			if *c.turns == 0 {
				d.stop = true
				return c.finish("No turns left.")
			}
			c.result.Status = "paused"
			order := key("4", "daily")
			order.Op.Cost.Turns = 1
			return order
		}
		if *v.Phase != 11 {
			return c.finish("Outside the spending phase. No order.")
		}
		if *v.Net != 0 {
			return c.finish("Prior planet activity. No new order.")
		}
		if c.opts.FoodPlanetCredits == 0 {
			return c.finish("No purchase authorized.")
		}
		d := key("4", "government_spending")
		d.Op.Cost.Turns = 1
		return d
	}
	if *v.Phase != 11 {
		return unexpected
	}
	if c.expect == "receipt" || c.expect == "return" {
		// Exhausting the quantity returns directly to Government Spending.
		// Otherwise stay at the same saved phase and leave the market.
		if *v.Net != 1 || *v.Credits != c.credits-c.price || *v.Planets != c.planets+1 {
			return unexpected
		}
		if c.expect == "receipt" && f.Prompt == "planet_type" {
			return key("Q", "return")
		}
		if f.Prompt != "government_spending" {
			return unexpected
		}
		c.result.Recap = fmt.Sprintf("One food planet for %d credits. Phase 11, %d credits, %d planets.", c.price, *v.Credits, *v.Planets)
		return c.finish("Stopped at Government Spending.")
	}
	if f.Prompt != c.expect || *v.Net != 0 || *v.Credits != c.credits || *v.Planets != c.planets {
		return unexpected
	}
	switch f.Prompt {
	case "government_spending":
		r := v.row("6", "Colonize Planets")
		if r == nil || r.Price == nil || *r.Price < 1 || r.Owned == nil || *r.Owned != c.planets {
			return unexpected
		}
		c.price = *r.Price
		if c.price > min(c.credits, c.opts.FoodPlanetCredits) {
			return c.finish("Price exceeds available budget.")
		}
		c.resources = map[string]int{"credits": c.credits}
		return key("6", "planet_type")
	case "planet_type":
		r := v.row("F", "Food")
		if r == nil || r.Owned == nil || *r.Owned < 0 || *r.Owned > c.planets || v.Available == nil || *v.Available < 1 {
			return unexpected
		}
		opts := []string{"buy one food planet", "keep credits"}
		choice, err := c.choose(ctx, model.Turn{
			Game: c.opts.Game, Goal: "Consider one food planet while preserving credits.",
			Stats:   map[string]int{"credits": c.credits, "price": c.price, "food_planets": *r.Owned, "planets": c.planets},
			Options: opts,
		})
		if err != nil {
			c.result.Recap += " Planning unavailable."
			return console.Decision{Stop: true}
		}
		if choice == opts[1] {
			return c.finish("Kept credits.")
		}
		if choice != opts[0] {
			return unexpected
		}
		return key("F", "planet_count")
	case "planet_count":
		if v.Label != "Food" || f.Max == nil || *f.Max < 1 || f.Default == nil || *f.Default != 0 {
			return unexpected
		}
		c.result.Recap = "One food planet requested. Check saved spending before retrying."
		d := key("1\n", "receipt")
		d.Op.Action |= policy.Purchase
		d.Op.Cost.Resources = map[string]int{"credits": c.price}
		return d
	}
	return unexpected
}

// Play a fresh SRE year. The new-turn counter excludes an unfinished
// turn, so do not treat a saved phase as another authorized year.
func (c *colonization) dailyTurn(ctx context.Context, f console.Frame) console.Decision {
	key := func(k string) console.Decision {
		return console.Decision{Keys: k, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
	}
	var v sreView
	switch f.Prompt {
	case "galaxy_menu":
		if json.Unmarshal(f.State, &v) != nil || v.Empire != c.opts.Character || v.Galaxy != c.opts.Galaxy || v.Turns == nil || *v.Turns != *c.turns-1 || v.Phase == nil || *v.Phase != 0 || v.Progress == nil || *v.Progress {
			return console.Decision{}
		}
		c.turns = v.Turns
		c.result.Recap = fmt.Sprintf("SRE year confirmed. %d turns left.", *v.Turns)
		return c.finish("Returned to the galaxy menu.")
	case "diplomacy", "covert", "bank":
		return key("Q")
	case "lottery_daily", "attack_message", "donate", "continue":
		return key("N")
	case "deposit":
		choices := []string{"deposit remaining funds", "keep credits on hand"}
		choice, err := c.choose(ctx, model.Turn{Game: c.opts.Game, Goal: "Balance savings against next year's upkeep.", Options: choices})
		if err != nil {
			c.result.Recap += " Planning unavailable."
			return console.Decision{Stop: true}
		}
		if choice == choices[0] {
			return key("Y")
		}
		return key("N")
	case "pay_upkeep":
		if json.Unmarshal(f.State, &v) == nil && v.Credits != nil && f.Required != nil && *f.Required >= 0 && *f.Required <= *v.Credits {
			return key("Y")
		}
	case "upkeep_amount", "feed_people", "feed_army":
		if f.Default != nil && f.Required != nil && *f.Default == *f.Required && *f.Required >= 0 {
			return key("\n")
		}
	case "food_market":
		return key("C")
	case "government_spending":
		if json.Unmarshal(f.State, &v) != nil || v.Galaxy != c.opts.Galaxy || v.Empire != c.opts.Character || v.Phase == nil || *v.Phase != 11 {
			return console.Decision{}
		}
		if v.row("Q", "Quit") != nil {
			return key("Q")
		}
		return key("\n")
	default:
		// This particular yes/no prompt has no named wire ID. Require the
		// complete numeric expense line and the exact final question.
		if f.Prompt == fmt.Sprintf("input_step_%d", f.Step) && bankOffer.MatchString(f.Text) {
			return key("N")
		}
	}
	return console.Decision{}
}

var bankOffer = regexp.MustCompile(`(?m)(?:^|\n)Your empire requires [0-9,]+ credits this year\.  You have [0-9,]+ credits\.\r?\nDo you wish to visit the bank\?  \[y/N\]\z`)
