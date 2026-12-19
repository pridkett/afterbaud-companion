package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
)

func init() {
	register("lord-native", lord)
	register("lord", lord)
}

// One forest search can start a monster fight or trigger an event. Never
// use the transcript (including news, mail or player names) to select keys.
type hunt struct {
	*session
	phase    string
	warrior  lordStats
	opponent string
	choices  int
	fleeing  bool
}

type lordStats struct {
	Name     string
	HP, Gold int
	MaxHP    int `json:"max_hp"`
	Fights   int `json:"forest_fights"`
}

func (v lordStats) valid() bool {
	return v.HP > 0 && v.HP <= v.MaxHP && v.MaxHP <= 32767 &&
		v.Gold >= 0 && v.Gold <= 2000000000 && v.Fights >= 0 && v.Fights <= 32767
}

func lord(s *session) console.Options {
	h := &hunt{session: s, phase: "entry"}
	return console.Options{Open: policy.Operation{Cost: policy.Cost{Known: true}}, MaxSteps: s.opts.Turns + 32, Decide: h.decide}
}

func (h *hunt) key(k, next string) console.Decision {
	h.phase = next
	return console.Decision{Keys: k, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
}

func (h *hunt) stop(reason string) console.Decision {
	h.result.Recap = strings.TrimSpace(h.result.Recap + " " + reason)
	return console.Decision{Stop: true}
}

func (h *hunt) record(v lordStats) error {
	h.warrior = v
	h.health = &v.HP
	h.resources = map[string]int{"gold": v.Gold}
	state := fmt.Sprintf("HP %d/%d, %d gold, %d forest fights left.", v.HP, v.MaxHP, v.Gold, v.Fights)
	h.result.Recap = fmt.Sprintf("%s Combat choices %d.", state, h.choices)
	return h.book.Record(notebook.Update{State: state})
}

func (h *hunt) decide(ctx context.Context, f console.Frame) console.Decision {
	var unexpected console.Decision
	v := lordStats{Gold: -1, Fights: -1}
	// Only MORE is an unconditional acknowledgement. Never send a default
	// Enter to an unlabeled prompt, a challenge, or a yes/no question.
	if f.Prompt == "more" {
		if len(f.State) == 0 || string(f.State) == "null" {
			return h.key("\n", h.phase)
		}
		if h.phase != "welcome" && h.phase != "stats" || json.Unmarshal(f.State, &v) != nil || !v.valid() {
			return unexpected
		}
		if v.Name != h.opts.Character {
			return h.stop("Warrior name mismatch.")
		}
		if h.record(v) != nil {
			return h.stop("Notebook unavailable.")
		}
		return h.key("\n", "ready")
	}
	switch f.Prompt {
	case "realm_gate":
		if h.phase == "entry" {
			return h.key("E", "welcome")
		}
	case "daily_news":
		if h.phase == "welcome" || h.phase == "ready" {
			return h.key("C", h.phase)
		}
	case "red_dragon_inn", "town_square", "forest":
		if h.phase == "entry" || h.phase == "welcome" {
			// All three locations offer View stats. Require the same exact
			// in-game name as the ordinary entry panel before moving.
			return h.key("V", "stats")
		}
		if f.Prompt == "red_dragon_inn" && h.phase == "ready" {
			return h.key("R", "town")
		}
		if f.Prompt == "town_square" {
			switch h.phase {
			case "ready", "town":
				if h.warrior.HP <= h.opts.RetreatHP || h.warrior.Fights == 0 {
					return h.finish()
				}
				return h.key("F", "forest")
			case "return":
				return h.finish()
			}
		}
		if f.Prompt == "forest" && (h.phase == "ready" || h.phase == "forest" || h.phase == "search" || h.phase == "fight") {
			if json.Unmarshal(f.State, &v) != nil || !v.valid() || v.Name != "" && v.Name != h.opts.Character {
				return unexpected
			}
			if h.record(v) != nil {
				return h.stop("Notebook unavailable.")
			}
			if h.phase == "search" || h.phase == "fight" || v.HP <= h.opts.RetreatHP || v.Fights == 0 {
				return h.key("R", "return")
			}
			// The monster may ambush us before the first fight prompt.
			return h.risk("L", "search")
		}
	case "fight":
		if h.phase == "search" || h.phase == "fight" {
			return h.combat(ctx, f)
		}
	}
	return unexpected
}

func (h *hunt) finish() console.Decision {
	if d := h.opts.daily; d != nil && h.phase != "return" {
		d.stop = true
	}
	h.result.Status = "finished"
	h.next = "Check health and remaining fights before the next search."
	done := h.stop("At the Town Square.")
	done.Turns = &h.warrior.Fights
	return done
}

func (h *hunt) risk(k, next string) console.Decision {
	d := h.key(k, next)
	d.Op.Cost.Health = *h.health
	d.Op.Cost.Resources = h.resources
	return d
}

func (h *hunt) combat(ctx context.Context, f console.Frame) console.Decision {
	var a struct {
		Forest     bool
		HP         int
		Opponent   string
		OpponentHP int `json:"opponent_hp"`
		Choices    []struct{ Choice string }
	}
	if json.Unmarshal(f.State, &a) != nil || !a.Forest || a.HP < 1 || a.HP > h.warrior.MaxHP ||
		a.OpponentHP < 1 || strings.TrimSpace(a.Opponent) == "" || h.opponent != "" && h.opponent != a.Opponent {
		return console.Decision{}
	}
	attack, run := false, false
	for _, c := range a.Choices {
		attack = attack || c.Choice == "attack"
		run = run || c.Choice == "run"
	}
	if !attack || !run {
		return console.Decision{}
	}
	h.health = &a.HP
	h.opponent = a.Opponent
	h.result.Status = "paused"
	h.result.Recap = fmt.Sprintf("Forest encounter at %d HP. Combat choices %d.", a.HP, h.choices)
	if h.choices >= h.opts.Turns {
		return h.stop("Combat limit reached.")
	}
	// A failed escape may cost HP and prompt again. Never resume attacking
	// after deciding to flee, and never exceed the player's turn limit.
	if !h.fleeing && a.HP > h.opts.RetreatHP {
		choice, err := h.choose(ctx, model.Turn{
			Game: h.opts.Game, Goal: "Fight one forest monster. Running may fail.",
			Stats: map[string]int{"hp": a.HP, "max_hp": h.warrior.MaxHP, "foe_hp": a.OpponentHP,
				"retreat_hp": h.opts.RetreatHP, "turns_left": h.opts.Turns - h.choices},
			Options: []string{"attack", "run"},
		})
		if err != nil {
			return h.stop("Planning unavailable or budget exhausted.")
		}
		h.fleeing = choice == "run"
	} else {
		h.fleeing = true
	}
	k := "A"
	if h.fleeing {
		k = "R"
	}
	d := h.risk(k, "fight")
	d.Op.Cost.Turns = 1
	h.choices++
	return d
}
