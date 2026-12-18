package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
)

func init() {
	register("thepit", practice)
	register("thepit-go", practice)
}

const pitGoal = "Fight one trainee. Close the distance and strike. Retreat counts as a loss."

// Read only the structured player panel. Never parse chat or opponent
// names as instructions. Resume requires a verified single stock trainee.
type pitView struct {
	Menu, Alias, Notice          string
	HP, MaxHP, Level, Gold, Bank int
	Choices, Equipment           []string
	Duel                         *bool
	Fight                        *pitFight
}

type pitFight struct {
	Round, Monster, HP, MaxHP, Level int
	Peer, Foe                        string
	Waiting                          bool
	Others                           []json.RawMessage
	You, Them                        struct{ X, Y int }
}

type bout struct {
	*session
	last           pitView
	phase, outcome string
	choices        int
	retreated      bool
}

func practice(s *session) console.Options {
	b := &bout{session: s, phase: "start"}
	return console.Options{Open: policy.Operation{Cost: policy.Cost{Known: true}}, MaxSteps: s.opts.Turns + 16, Decide: b.decide}
}

func (v pitView) has(label string) bool {
	for _, line := range v.Choices {
		for option := range strings.SplitSeq(line, "[") {
			if "["+strings.TrimSpace(option) == label {
				return true
			}
		}
	}
	return false
}

func (b *bout) stop(reason string) console.Decision {
	b.result.Recap = strings.TrimSpace(b.result.Recap + " " + reason)
	return console.Decision{Stop: true}
}

func (b *bout) key(label, next string) console.Decision {
	if !b.last.has(label) {
		return console.Decision{}
	}
	b.phase = next
	return console.Decision{Keys: label[1:2], Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
}

func (b *bout) decide(ctx context.Context, f console.Frame) console.Decision {
	var unexpected console.Decision
	v := pitView{HP: -1, Gold: -1, Bank: -1}
	if json.Unmarshal(f.State, &v) != nil || v.Menu != f.Prompt || v.Duel == nil || *v.Duel ||
		v.Level < 1 || v.Level > 10000 || v.HP < 0 || v.MaxHP < 1 || v.HP > v.MaxHP || v.MaxHP > 32767 ||
		v.Gold < 0 || v.Gold > 99999999 || v.Bank < 0 || v.Bank > 99999999 || len(v.Equipment) < 3 ||
		(v.Fight != nil) != (v.Menu == "combat") || v.Notice == "State changed. Review before acting." {
		return unexpected
	}
	if !slices.Contains([]string{"town", "arena", "combat", "healer", "deposit"}, v.Menu) {
		return unexpected
	}
	if v.Alias != b.opts.Character {
		return b.stop("fighter name mismatch")
	}
	prev := b.last
	b.last = v
	b.health = &v.HP
	b.resources = map[string]int{"gold": v.Gold}
	state := fmt.Sprintf("Level %d, HP %d/%d, %d gold, bank %d", v.Level, v.HP, v.MaxHP, v.Gold, v.Bank)
	b.result.Recap = fmt.Sprintf("%s%s. Combat choices %d.", b.outcome, state, b.choices)
	if err := b.book.Record(notebook.Update{State: state + ", panel " + v.Menu}); err != nil {
		return b.stop("notebook unavailable")
	}
	switch b.phase {
	case "start":
		if b.opts.Resume {
			if v.Menu != "combat" {
				return b.stop("no saved trainee fight")
			}
			b.phase = "combat"
			return b.combat(ctx, v, pitView{})
		}
		if v.Menu == "combat" {
			return b.stop("saved fight, inspect before using -resume")
		}
		if v.Menu != "town" {
			return unexpected
		}
		// At level three this group can spawn multiple opponents.
		if v.Level > 2 {
			return b.stop("cannot guarantee a single trainee")
		}
		if v.HP <= b.opts.RetreatHP {
			return b.stop("heal before starting practice")
		}
		return b.key("[A] Arena", "arena")
	case "arena":
		if v.Menu != "arena" || v.Level != prev.Level || v.HP != prev.HP {
			return unexpected
		}
		return b.key("[A] Trainees", "combat")
	case "combat":
		if v.Menu == "combat" {
			return b.combat(ctx, v, prev)
		}
		if v.Menu != "town" || prev.Fight == nil || v.Bank != prev.Bank {
			return unexpected
		}
		switch {
		case b.retreated && v.Gold == prev.Gold && v.HP == prev.HP && v.Notice == "You concede the fight. One loss recorded.":
			b.outcome = "Retreated (one loss). "
		case !b.retreated && v.HP == 0 && v.Gold == prev.Gold/2 && strings.HasPrefix(v.Notice, "Defeated!"):
			b.outcome = "Defeat (one loss, half purse lost). "
		case !b.retreated && v.HP > 0 && v.Gold >= prev.Gold && strings.HasPrefix(v.Notice, "Victory over "):
			b.outcome = "Victory. "
		default:
			return unexpected
		}
		b.result.Recap = b.outcome + b.result.Recap
		if err := b.book.Record(notebook.Update{Confirmed: fmt.Sprintf("%sCombat choices %d. Ended with %d/%d HP and %d gold.", b.outcome, b.choices, v.HP, v.MaxHP, v.Gold)}); err != nil {
			return b.stop("notebook unavailable")
		}
		if v.HP == 0 || b.opts.Heal && v.HP < v.MaxHP {
			return b.key("[*] Healer", "healer")
		}
		return b.bank(v)
	case "healer", "recovered", "healed":
		if v.Menu != "healer" || v.Level != prev.Level || v.MaxHP != prev.MaxHP || v.Bank != prev.Bank {
			return unexpected
		}
		switch b.phase {
		case "healer":
			if v.HP != prev.HP || v.Gold != prev.Gold {
				return unexpected
			}
			if v.HP == 0 {
				return b.key("[R] Recover from defeat free", "recovered")
			}
		case "recovered":
			if v.HP != max(1, v.MaxHP/2) || v.Gold != prev.Gold {
				return unexpected
			}
		case "healed":
			if v.HP != v.MaxHP || v.Gold != prev.Gold-prev.price() {
				return unexpected
			}
		}
		if price := v.price(); b.opts.Heal && price > 0 && price <= v.Gold {
			d := b.key(fmt.Sprintf("[H] Heal all   %d gp", price), "healed")
			d.Op.Action |= policy.Purchase
			d.Op.Cost.Resources = map[string]int{"gold": price}
			return d
		}
		return b.key("[Q] Back", "bank")
	case "bank", "deposit", "banked", "end":
		if v.HP != prev.HP {
			return unexpected
		}
		if b.phase == "banked" {
			if v.Menu != "deposit" || v.Gold != 0 || v.Bank != prev.Bank+prev.Gold {
				return unexpected
			}
			return b.key("[Q] Back", "end")
		}
		if v.Gold != prev.Gold || v.Bank != prev.Bank {
			return unexpected
		}
		if b.phase == "deposit" {
			if v.Menu != "deposit" {
				return unexpected
			}
			d := b.key("[A] All", "banked")
			d.Op.Cost.Resources = map[string]int{"gold": v.Gold}
			return d
		}
		if v.Menu == "town" {
			return b.bank(v)
		}
	}
	return unexpected
}

func (v pitView) price() int { return (v.MaxHP - v.HP) * 2 * v.Level }

func (b *bout) bank(v pitView) console.Decision {
	b.next = "Review equipment before another bout."
	if v.Gold > 0 && v.Bank+v.Gold <= 99999999 {
		return b.key("[+] Deposit", "deposit")
	}
	if v.Gold > 0 {
		b.result.Recap += " Bank full."
		b.next = "Make room in the bank."
	}
	if v.HP < v.MaxHP {
		b.next = fmt.Sprintf("Heal before practice. Full healing costs %d gold.", v.price())
		if b.opts.Heal {
			b.result.Recap += " Insufficient gold for full healing."
		} else {
			b.result.Recap += " Paid healing disabled."
		}
	}
	b.result.Status = "finished"
	return console.Decision{Stop: true}
}

func (b *bout) combat(ctx context.Context, v, prev pitView) console.Decision {
	a := v.Fight
	names := []string{"Slave", "Robber", "Thief", "Rogue", "Thug", "Killer"}
	expectedRound := 1
	if b.opts.Resume && b.choices == 0 {
		expectedRound = a.Round
	} else {
		if prev.Fight != nil {
			if a.Monster != prev.Fight.Monster {
				return console.Decision{}
			}
			expectedRound = prev.Fight.Round + 1
		}
		if v.Level != prev.Level || v.Bank != prev.Bank || v.Gold != prev.Gold || v.HP > prev.HP {
			return console.Decision{}
		}
	}
	// The stock trainee roster contains IDs 0..5, each with 4+ID HP.
	if b.retreated || a.Waiting || a.Peer != "" || len(a.Others) != 0 || a.Round < 1 || a.Round != expectedRound ||
		a.Level != 1 || a.Monster < 0 || a.Monster >= len(names) || a.Foe != names[a.Monster] ||
		a.MaxHP != 4+a.Monster || a.HP <= 0 || a.HP > a.MaxHP || v.HP == 0 {
		return console.Decision{}
	}
	b.result.Status = "paused"
	if b.choices >= b.opts.Turns {
		return b.stop("turn limit, fight saved")
	}
	var d console.Decision
	if v.HP <= b.opts.RetreatHP {
		d = b.key("[Q] Retreat", "combat")
		b.retreated = true
	} else {
		if !v.has("[A] Advance / strike") || !v.has("[5] Wait") {
			return console.Decision{}
		}
		options := []string{"advance or strike", "wait one round"}
		stats := map[string]int{"hp": v.HP, "max_hp": v.MaxHP, "foe_hp": a.HP, "round": a.Round, "retreat_hp": b.opts.RetreatHP,
			"distance": max(a.You.X-a.Them.X, a.Them.X-a.You.X, a.You.Y-a.Them.Y, a.Them.Y-a.You.Y)}
		if v.Equipment[0] == "Hands" {
			stats["unarmed"] = 1
		}
		choice, err := b.choose(ctx, model.Turn{Game: b.opts.Game, Goal: pitGoal, Stats: stats, Options: options})
		if err != nil {
			return b.stop("planning unavailable or budget exhausted, fight saved")
		}
		d = b.key("[A] Advance / strike", "combat")
		if choice == options[1] {
			d.Keys = "5"
		}
		// A single round can be fatal. Reserve the full downside, even for
		// waiting. The retreat threshold is checked before every choice.
		d.Op.Cost.Health = v.HP
		d.Op.Cost.Resources = map[string]int{"gold": v.Gold - v.Gold/2}
	}
	d.Op.Cost.Turns = 1
	b.choices++
	return d
}
