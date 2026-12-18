package link

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"afterbaud-companion/internal/model"
)

// Only these player counters may leave a game. Never open a second console,
// send keystrokes or forward a whole MCP response to the model.
var counters = map[string][]string{
	"bre-native":  {"gold", "bank", "food", "regions", "turns"},
	"lord-native": {"gold", "bank", "xp", "level", "hp", "max_hp", "forest_fights"},
}

var balanceQuestion = regexp.MustCompile("^(?:how (?:much|many) |what(?:'s| is| are) (?:my )?|show (?:me )?(?:my )?|my )?(gold|money|cash|balance|xp|exp|experience(?: points)?|hp|health|level|turns|regions|food|forest fights|bank)(?: do i have| have i got| left| remaining| right now| now)?$")

func (b *Board) playerAdvice(ctx context.Context, game string, s *model.Scene) string {
	fields := counters[game]
	if len(fields) == 0 {
		return ""
	}
	values := map[string]int64{}
	for _, o := range s.Objects {
		if slices.Contains(fields, o.Name) {
			if n, err := strconv.ParseInt(o.Action, 10, 64); err == nil {
				values[o.Name] = n
			}
		}
	}
	s.Objects = nil
	saved := len(values) == 0
	if saved && b.hasRight(game, "read") {
		if tool := b.gameTool(game, "companion_stats"); tool != "" {
			var result map[string]int64
			if b.callHelper(ctx, tool, struct{}{}, &result) == nil {
				for _, k := range fields {
					if n, ok := result[k]; ok {
						values[k] = n
					}
				}
			}
		}
	}
	label := "Current"
	if saved {
		label = "Last saved"
	}
	if len(values) > 0 {
		s.Stats = values
		s.Panel = label + " stats / " + s.Panel
	}
	m := balanceQuestion.FindStringSubmatch(strings.ToLower(strings.Trim(strings.TrimSpace(s.Question), " ?.!")))
	if m == nil {
		return ""
	}
	k := m[1]
	switch k {
	case "money", "cash", "balance":
		k = "gold"
	case "experience", "experience points", "exp":
		k = "xp"
	case "health":
		k = "hp"
	case "forest fights":
		k = "forest_fights"
	}
	n, ok := values[k]
	if !ok {
		if !slices.Contains(fields, k) {
			return "This game does not report that stat to Companion."
		}
		return "No player stats available. Check the game's companion_stats tool and your character registration."
	}
	if k == "gold" {
		if bank, ok := values["bank"]; ok {
			return fmt.Sprintf("%s gold: %d on hand, %d in the bank.", label, n, bank)
		}
	}
	if k == "xp" || k == "hp" {
		k = strings.ToUpper(k)
	}
	return fmt.Sprintf("%s %s: %d.", label, strings.ReplaceAll(k, "_", " "), n)
}
