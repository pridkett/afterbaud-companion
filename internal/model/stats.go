package model

import (
	"context"
	"encoding/json"
)

// Read only the worker's advertised status tool. Keep known numeric fields
// separate from live state. Saved data can inform strategy but cannot
// establish ownership, authorize spending, or prove a turn was completed.
var statusReads = map[string]struct {
	tool   string
	fields []string
}{
	"bre-native":    {"get_realm_overview", []string{"turns_left", "population_millions"}},
	"lord":          {"get_warrior_status", []string{"hp", "max_hp", "forest_fights", "level"}},
	"usurper":       {"get_adventurer_status", []string{"hp", "max_hp", "fights"}},
	"sre":           {"get_empire_economy", []string{"turns_left", "population_millions", "food_megatons"}},
	"thepit":        {"get_gladiator_status", []string{"hp", "max_hp", "level"}},
	"tradewars-go":  {"get_trader_status", []string{"turns", "shields"}},
	"the-realms":    {"get_ruler_resources", []string{"movement_left"}},
	"kitty-planets": {"get_fleet", []string{"turn", "total_ships"}},
}

// SavedStats selects only the numeric counters for the selected game.
// For a general question, identify the worker by its advertised read.
func (skill Skill) SavedStats(ctx context.Context, family string) (map[string]int, error) {
	for _, tool := range skill.Tools {
		for name, read := range statusReads {
			if family != "" && name != family || tool.Name != read.tool {
				continue
			}
			raw, err := tool.Read(ctx)
			if err != nil {
				return nil, err
			}
			data, ok := raw.(json.RawMessage)
			var stats map[string]json.RawMessage
			if !ok || json.Unmarshal(data, &stats) != nil {
				return nil, nil
			}
			saved := make(map[string]int)
			for _, field := range read.fields {
				var n *int
				if json.Unmarshal(stats[field], &n) == nil && n != nil && *n >= 0 && *n <= 2_000_000_000 {
					saved[field] = *n
				}
			}
			return saved, nil
		}
	}
	return nil, nil
}
