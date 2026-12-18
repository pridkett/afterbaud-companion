package shift

import (
	"encoding/json"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
)

type Schemas = interface {
	GameSchema(string, string) json.RawMessage
}

var structuredJobs = map[string]func(Schemas, string) bool{}

// RegisterSolo exposes a structured job to scan using the adapter's own
// preflight. The check must inspect local schemas only.
func RegisterSolo(id string, supports func(Schemas, string) bool) {
	if id == "" || supports == nil || structuredJobs[id] != nil {
		panic("invalid solo adapter")
	}
	structuredJobs[id] = supports
}

func Solo(b *link.Board, game string) string {
	if !b.JobTools() {
		return ""
	}
	return familyFor(b, game)
}

func familyFor(b Schemas, game string) string {
	if jobs[game] != nil {
		check := structuredJobs[game]
		if check != nil && check(b, game) {
			return game
		}
		return ""
	}
	return consoleFamily(b, game)
}

// Each pair names two distinct game operations with a ConsoleStep input.
// They identify the worker without invoking either operation. The three
// generic console tools alone never identify a game's prompt language.
var signatures = map[string][2]string{
	"thepit":  {"enter_arena", "fight_trainee"},
	"lord":    {"visit_forest", "look_for_trouble"},
	"usurper": {"enter_dungeon", "attack_dungeon_enemy"},
	breID:     {"get_realm_status", "start_realm_turn"},
	"sre":     {"get_empire_status", "start_empire_turn"},
}

func consoleFamily(b Schemas, game string) string {
	if !console.Supported(b, game) {
		return ""
	}
	var family string
	for id, pair := range signatures {
		if console.StepSchema(b.GameSchema(game, pair[0])) && console.StepSchema(b.GameSchema(game, pair[1])) {
			if family != "" {
				return ""
			}
			family = id
		}
	}
	// Never reinterpret a built-in installation as a different game.
	known := game
	switch game {
	case "thepit-go":
		known = "thepit"
	case "lord-native":
		known = "lord"
	case "usurper-go":
		known = "usurper"
	}
	if games[game] != nil && known != family {
		return ""
	}
	return family
}
