package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
)

func init() {
	register("usurper", usurper)
	register("usurper-go", usurper)
}

// Only enter solo monster combat from our own verified Main Street prompt.
// Saved encounters can belong to another objective, such as a quest or raid.
type dungeonVisit struct {
	*session
	phase         string
	typed, rounds int
	retreat       bool
	last          dungeonPanel
	gold          int
}

type dungeonPanel struct {
	Name             string
	Level, HP, Floor int
	MaxHP            int `json:"max_hp"`
	Fights           int `json:"fights_left"`
	Gold             int
	Enemies          []struct {
		Index, HP int
		Selected  bool
	}
	Actions []struct{ Tool, Choice, Label string }
}

type dungeonRound struct {
	Damage int `json:"damage_taken"`
	Gain   int `json:"gold_gained"`
	Lost   int `json:"gold_lost"`
}

func (v *dungeonVisit) receipt(f console.Frame) (dungeonRound, bool) {
	r := dungeonRound{Damage: -1, Gain: -1}
	ok := json.Unmarshal(f.Round, &r) == nil && r.Damage >= 0 && r.Gain >= 0 && r.Gain <= 2000000000-v.gold
	return r, ok
}

func usurper(s *session) console.Options {
	v := &dungeonVisit{session: s, phase: "open"}
	return console.Options{Open: policy.Operation{Cost: policy.Cost{Known: true}}, MaxSteps: s.opts.Turns + 27, Decide: v.decide, Completed: v.defeat}
}

func (v *dungeonVisit) key(key, next string) console.Decision {
	v.phase = next
	return console.Decision{Keys: key, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
}

func (v *dungeonVisit) stop(reason string) console.Decision {
	v.result.Recap = strings.TrimSpace(v.result.Recap + " " + reason)
	return console.Decision{Stop: true}
}

var newAdventurer = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{2,20}$`)

func (v *dungeonVisit) create(f console.Frame) console.Decision {
	var d console.Decision
	if !v.opts.Create || f.Prompt != v.phase {
		return d
	}
	name := v.opts.Character
	switch v.phase {
	case "character_name":
		if !newAdventurer.MatchString(name) || strings.EqualFold(name, "sysop") {
			return v.stop("use 3–21 letters, digits, underscores or hyphens starting with a letter, excluding Sysop")
		}
		var state struct{ Length *int }
		if json.Unmarshal(f.State, &state) != nil || state.Length == nil || *state.Length != v.typed ||
			v.typed > 0 && f.Text != name[v.typed-1:v.typed] {
			return d
		}
		if v.typed == len(name) {
			d = v.key("\r", "character_race")
		} else {
			d = v.key(name[v.typed:v.typed+1], "character_name")
			v.typed++
		}
	case "character_race":
		if strings.Contains(f.Text, "\n  5  Troll     HP 20 ") {
			d = v.key("5", "character_profession")
		}
	case "character_profession":
		if strings.Contains(f.Text, "\n  3  Barbarian HP +5 ") {
			d = v.key("3", "character_gender")
		}
	case "character_gender":
		if strings.Contains(f.Text, "\n  F  Female") {
			d = v.key("F", "character_customize")
		}
	case "character_customize":
		if f.Text == "Customize your description, menus and battle phrases? (y/N)" {
			d = v.key("N", "town")
		}
	}
	d.Op.Action |= policy.Register
	return d
}

func (v *dungeonVisit) decide(ctx context.Context, f console.Frame) console.Decision {
	var unexpected console.Decision
	if v.phase == "open" {
		if v.opts.Resume {
			return v.stop("review saved encounters in person")
		}
		v.phase = "town"
		if f.Prompt == "character_name" {
			v.phase = f.Prompt
		}
	}
	if strings.HasPrefix(v.phase, "character_") {
		return v.create(f)
	}
	if f.Prompt != "main_street" && f.Prompt != "dungeon_combat" {
		return unexpected
	}

	p := dungeonPanel{Fights: -1, Gold: -1}
	if json.Unmarshal(f.State, &p) != nil || p.Level < 1 || p.Level > 100 || p.HP < 1 || p.HP > p.MaxHP ||
		p.Fights < 0 || p.Fights > 999999999 || p.Floor < 1 || p.Floor > 101 {
		return unexpected
	}
	if p.Name != v.opts.Character {
		return v.stop("character name mismatch")
	}
	town := f.Prompt == "main_street"
	if town && (p.Gold < 0 || p.Gold > 2000000000 || len(p.Enemies) != 0 || len(p.Actions) != 0) {
		return unexpected
	}
	switch v.phase {
	case "town":
		if !town || len(f.Round) > 0 {
			return unexpected
		}
		v.gold = p.Gold
	case "combat":
		if p.Level != v.last.Level || p.MaxHP != v.last.MaxHP || p.Floor != v.last.Floor {
			return unexpected
		}
		if v.rounds == 0 {
			if town || p.HP != v.last.HP || p.Fights != v.last.Fights-1 || len(f.Round) > 0 {
				return unexpected
			}
		} else {
			round, ok := v.receipt(f)
			if !ok || round.Damage != v.last.HP-p.HP || round.Lost != 0 || p.Fights != v.last.Fights {
				return unexpected
			}
			v.gold += round.Gain
			if town && p.Gold != v.gold {
				return unexpected
			}
		}
	default:
		return unexpected
	}

	state := fmt.Sprintf("Level %d, HP %d/%d, floor %d, %d fights left", p.Level, p.HP, p.MaxHP, p.Floor, p.Fights)
	v.result.Recap = fmt.Sprintf("%s. Combat choices %d.", state, v.rounds)
	if err := v.book.Record(notebook.Update{State: state + ", panel " + f.Prompt}); err != nil {
		return v.stop("notebook unavailable")
	}
	v.last = p
	v.health = &p.HP
	v.resources = map[string]int{"gold": v.gold, "fights": p.Fights}
	if !town {
		return v.fight(ctx, p)
	}
	if v.phase == "town" {
		if v.opts.daily != nil && (p.Fights == 0 || p.HP <= v.opts.RetreatHP) {
			v.opts.daily.stop = true
			v.result.Status = "finished"
			return console.Decision{Stop: true, Turns: &p.Fights}
		}
		if p.Level >= 100 || p.Floor > p.Level || p.Fights == 0 || p.HP <= v.opts.RetreatHP {
			return v.stop("check floor, remaining fights and health before entering")
		}
		d := v.key("F", "combat")
		d.Op.Cost.Resources = map[string]int{"fights": 1}
		v.result.Status = "paused"
		return d
	}
	outcome := "Solo encounter completed."
	if v.retreat {
		outcome = "Escaped the dungeon."
	}
	if err := v.book.Record(notebook.Update{Confirmed: outcome + " " + state}); err != nil {
		return v.stop("notebook unavailable")
	}
	v.next = "Review health and equipment before returning to the dungeon."
	v.result.Status = "finished"
	d := v.stop(outcome)
	d.Turns = &p.Fights
	return d
}

// A lethal blow ends the session directly. Do not keep the previous HP
// or report a normal game outcome as a board refusal.
func (v *dungeonVisit) defeat(f console.Frame) bool {
	if f.Reason != "death" || v.phase != "combat" || v.rounds == 0 {
		return false
	}
	r, ok := v.receipt(f)
	if !ok || r.Damage < v.last.HP || r.Lost != v.gold+r.Gain {
		return false
	}
	recap := fmt.Sprintf("Defeat on floor %d. HP 0/%d, lost %d gold. Combat choices %d.", v.last.Floor, v.last.MaxHP, r.Lost, v.rounds)
	if err := v.book.Record(notebook.Update{State: recap, Confirmed: recap}); err != nil {
		return false
	}
	v.next = "Wait for the next board day before returning."
	v.result.Status, v.result.Recap = "finished", recap
	return true
}

func (v *dungeonVisit) fight(ctx context.Context, p dungeonPanel) console.Decision {
	if len(p.Enemies) < 1 || len(p.Enemies) > 17 {
		return console.Decision{}
	}
	for i, m := range p.Enemies {
		if m.Index != i+1 || m.Selected != (i == 0) || m.HP < 1 {
			return console.Decision{}
		}
	}
	var attack, retreat bool
	for _, a := range p.Actions {
		if a.Tool != "dungeon_action" {
			return console.Decision{}
		}
		switch a.Choice {
		case "attack":
			if attack || a.Label != "Attack" {
				return console.Decision{}
			}
			attack = true
		case "retreat":
			if retreat || a.Label != fmt.Sprintf("Retreat (50%% chance of failure, lose 3-%d HP)", p.Floor*10+2) {
				return console.Decision{}
			}
			retreat = true
		case "heal_attack", "target", "cast", "profession_attack":
			// These other solo actions are never offered to the planner.
		default:
			return console.Decision{}
		}
	}
	if !attack || !retreat {
		return console.Decision{}
	}
	if v.rounds >= v.opts.Turns {
		return v.stop("turn limit, encounter saved")
	}
	if p.HP <= v.opts.RetreatHP {
		v.retreat = true
	} else if !v.retreat {
		options := []string{"attack selected monster", "attempt retreat"}
		stats := map[string]int{"hp": p.HP, "max_hp": p.MaxHP, "level": p.Level, "floor": p.Floor, "monsters": len(p.Enemies),
			"target_hp": p.Enemies[0].HP, "retreat_hp": v.opts.RetreatHP, "round": v.rounds + 1}
		choice, err := v.choose(ctx, model.Turn{Game: v.opts.Game, Goal: "Finish one solo encounter. Retreat can fail and deal damage.", Stats: stats, Options: options})
		if err != nil {
			return v.stop("planning unavailable or budget exhausted, encounter saved")
		}
		v.retreat = choice == options[1]
	}
	d := v.key("A", "combat")
	if v.retreat {
		d.Keys = "R"
	}
	// Even a failed retreat can cost all remaining HP and pocket gold.
	d.Op.Cost.Health = p.HP
	d.Op.Cost.Resources = map[string]int{"gold": v.gold}
	d.Op.Cost.Turns = 1
	v.rounds++
	return d
}
