package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
)

// The guide is untrusted reference material. Only adapter-supplied choices
// can be selected, even when a game publishes additional MCP operations.
type dailyPlay struct {
	style, guide            string
	character               notebook.Character
	risk, aggression, greed int
	visited                 map[realmsHex]bool
	sectors                 map[int]bool
	history                 link.History
	saved                   map[string]int
	completed               int
	recoveredInput          bool
	stop, cleanPause        bool
}

func ValidStyle(style string) bool {
	return slices.Contains([]string{"persona", "cautious", "bold", "merchant"}, style)
}

func (d *dailyPlay) prepare(c notebook.Character) {
	dials := c.Dials
	d.risk, d.aggression, d.greed = dials["risk"], dials["aggression"], dials["greed"]
	switch d.style {
	case "persona":
		d.character = c
	case "cautious":
		d.risk, d.aggression, d.greed = 2, 2, 3
	case "bold":
		d.risk, d.aggression, d.greed = 9, 9, 6
	case "merchant":
		d.risk, d.aggression, d.greed = 5, 3, 10
	}
}

func (d *dailyPlay) strategy() string {
	base := fmt.Sprintf("%s (risk %d, aggression %d, greed %d of 10)", d.style, d.risk, d.aggression, d.greed)
	if d.style != "persona" {
		return base
	}
	c := d.character
	return fmt.Sprintf("%s. Priority %s, habit %s, lucky number %d, loyalty %d, chattiness %d.", base, c.Priority, c.Habit, c.LuckyNumber, c.Dials["loyalty"], c.Dials["chattiness"])
}

// Read only the worker's advertised status tool. Keep known numeric fields
// separate from live state. Saved data can inform strategy but cannot
// establish ownership, authorize spending, or prove a turn was completed.
var statusReads = map[string]struct {
	tool   string
	fields []string
}{
	breID:          {"get_realm_overview", []string{"turns_left", "population_millions"}},
	"lord":         {"get_warrior_status", []string{"hp", "max_hp", "forest_fights", "level"}},
	"usurper":      {"get_adventurer_status", []string{"hp", "max_hp", "fights"}},
	"sre":          {"get_empire_economy", []string{"turns_left", "population_millions", "food_megatons"}},
	"thepit":       {"get_gladiator_status", []string{"hp", "max_hp", "level"}},
	"tradewars-go": {"get_trader_status", []string{"turns", "shields"}},
	"the-realms":   {"get_ruler_resources", []string{"movement_left"}},
	planetsID:      {"get_fleet", []string{"turn", "total_ships"}},
}

func (d *dailyPlay) loadSkill(ctx context.Context, skill model.Skill, family string) error {
	d.guide = skill.Instructions
	read := statusReads[family]
	for _, tool := range skill.Tools {
		if tool.Name != read.tool {
			continue
		}
		raw, err := tool.Read(ctx)
		if err != nil {
			return err
		}
		data, ok := raw.(json.RawMessage)
		var stats map[string]json.RawMessage
		if !ok || json.Unmarshal(data, &stats) != nil {
			// A new player or an older installation may have no saved status.
			return nil
		}
		d.saved = make(map[string]int)
		for _, field := range read.fields {
			var n *int
			if json.Unmarshal(stats[field], &n) == nil && n != nil && *n >= 0 && *n <= 2_000_000_000 {
				d.saved[field] = *n
			}
		}
		break
	}
	return nil
}

// A local strategy also works without a provider. Never synthesize an
// operation or deliberately lose a fight for the sake of variety.
func (d *dailyPlay) pick(t model.Turn) string {
	a := t.Stats
	if len(t.Options) < 2 {
		return t.Options[0]
	}
	c := d.character
	protect := c.Priority == "security" || c.Habit == "reserve"
	switch t.Options[0] {
	case "buy one agricultural region":
		// A cautious ruler protects cash, an expansionist keeps growing, and
		// a merchant only buys when food capacity is lagging.
		reserve := reserveGold + (10-d.risk)*400
		target := 2 + d.risk/3
		if protect {
			reserve += 1500
		}
		if c.Priority == "growth" {
			target++
		}
		if d.greed >= 9 || c.Priority == "wealth" {
			target = 2
		}
		// Use saved population only as an early food pressure signal. All
		// purchase authority, prices and cash come from the live frame.
		foodBuffer := max(1, d.saved["population_millions"]/10)
		if a["gold"]-a["price"] < reserve || a["agricultural"]*10 >= a["regions"]*target && a["food"] >= foodBuffer {
			return t.Options[1]
		}
	case "deposit remaining funds":
		if !protect && d.risk > 3 {
			return t.Options[1]
		}
	case "attack", "attack selected monster":
		// A cautious fighter backs off sooner after taking heavy losses.
		threshold := 12 - d.risk
		if c.Priority == "security" {
			threshold += 3
		}
		if c.Habit == "opportunist" && max(a["foe_hp"], a["target_hp"]) > a["hp"] {
			threshold += 4
		}
		if d.risk < 5 && d.saved["hp"] > a["hp"]*2 {
			threshold += 2
		}
		if a["hp"]*20 <= a["max_hp"]*threshold && max(a["foe_hp"], a["target_hp"]) > a["hp"]*d.aggression/5 {
			return t.Options[1]
		}
	case "advance or strike":
		if (d.aggression < 4 || c.Habit == "opportunist") && a["distance"] > 2 && a["round"] == 1 {
			return t.Options[1]
		}
	default:
		if t.Game == "the-realms" || t.Game == "tradewars-go" {
			if c.Habit == "lucky" {
				return t.Options[(c.LuckyNumber-1)%len(t.Options)]
			}
			if c.Priority == "discovery" {
				return t.Options[len(t.Options)-1]
			}
			if protect {
				return t.Options[0]
			}
			return t.Options[((len(t.Options)-1)*(max(1, d.risk)-1)+4)/9]
		}
	}
	return t.Options[0]
}
