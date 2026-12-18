package link

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"afterbaud-companion/internal/model"
)

// Bind each model-visible name to one free player read on this installation.
// A read-only annotation alone doesn't rule out a turn cost or private mail.
func (b *Board) hintTools(game string) []model.HintTool {
	if !b.hasRight(game, "read") {
		return nil
	}
	var tools []model.HintTool
	add := func(suffix, desc string, project func(json.RawMessage) any) {
		name := b.gameTool(game, suffix)
		if name == "" || !b.readOnly[name] || !(fields{}).check(b.schemas[name], true) {
			return
		}
		tools = append(tools, model.HintTool{Name: suffix, Description: desc, Read: func(ctx context.Context) (any, error) {
			lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			read, _, err := b.RefreshGrant(lookup, game)
			if err != nil || !read {
				return nil, errDeclined
			}
			var result json.RawMessage
			if b.call(lookup, name, struct{}{}, &result) != nil {
				return nil, nil
			}
			return project(result), nil
		}})
	}
	if game == "bre-native" {
		add("get_realm_balances", "Check your last saved BRE money, including gold on hand, bank deposits and total in GM. Prefer newer live figures.", func(raw json.RawMessage) any {
			var saved struct{ Gold, Bank *int32 }
			if json.Unmarshal(raw, &saved) != nil || saved.Gold == nil || saved.Bank == nil {
				return nil
			}
			return map[string]int64{"gold_on_hand": int64(*saved.Gold), "bank": int64(*saved.Bank), "total": int64(*saved.Gold) + int64(*saved.Bank)}
		})
		add("get_realm_overview", "Check your saved turns, protection, food, population, taxes, support, region counts and military forces.", func(raw json.RawMessage) any {
			var view struct {
				Years      *int32           `json:"years_played"`
				Turns      *int32           `json:"turns_left"`
				Protection *int32           `json:"protection_left"`
				Food       *int32           `json:"food"`
				Population *int32           `json:"population_millions"`
				Support    *int32           `json:"support_percent"`
				Tax        *int32           `json:"tax_percent"`
				Regions    map[string]int32 `json:"regions"`
				Military   map[string]int32 `json:"military"`
			}
			if json.Unmarshal(raw, &view) != nil || view.Turns == nil || !validCounts(view.Regions, "coastal", "river", "agricultural", "desert", "industrial", "urban", "mountain", "technology", "waste") ||
				!validCounts(view.Military, "troopers", "jets", "turrets", "tanks", "bombers", "carriers") {
				return nil
			}
			return view
		})
	}
	add("get_player_guide", "Read the built-in player manual for game rules, menus and strategy.", func(raw json.RawMessage) any {
		var guide struct{ Title, Text string }
		if json.Unmarshal(raw, &guide) != nil || len(guide.Title) > 96 || len(guide.Text) > 16<<10 || strings.TrimSpace(guide.Title) == "" || strings.TrimSpace(guide.Text) == "" {
			return nil
		}
		return guide
	})
	if game == "kitty-planets" {
		add("rules", "Read the Kitty Planets strategy and victory rules.", func(raw json.RawMessage) any {
			var rules struct{ Guide string }
			if json.Unmarshal(raw, &rules) != nil || rules.Guide == "" || len(rules.Guide) > 4096 {
				return nil
			}
			return rules
		})
	}
	return tools
}

func validCounts(counts map[string]int32, keys ...string) bool {
	if len(counts) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := counts[k]; !ok {
			return false
		}
	}
	return true
}
