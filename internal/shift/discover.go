package shift

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/structured"
)

// Bind an existing character from the authenticated player's own panel.
// No aliases from public rosters, transcripts or the model are identities.
// The regular adapter verifies this binding again before spending a turn.
func discover(ctx context.Context, b Board, o *Options, family string) (console.Result, error) {
	closed := console.Result{Closed: true}
	board, account := b.Identity()
	t := policy.Target{Board: board, Account: account, Game: o.Game, Character: "[account discovery]"}
	allowed := policy.Play | policy.Observe
	task := policy.Task{Target: t, Mode: policy.Autonomous, Allowed: allowed, Limits: policy.Limits{Duration: o.Duration, UntilCanceled: o.Duration == 0}}
	run, err := policy.New(task, allowed, func(ctx context.Context) (policy.Authority, error) {
		r, w, e := b.RefreshGrant(ctx, o.Game)
		if e != nil || !r || !w {
			return policy.Authority{}, policy.ErrDenied
		}
		return policy.Authority{Target: t, Mode: policy.Autonomous, Allowed: allowed, Read: r, Write: w}, nil
	})
	if err != nil {
		return closed, err
	}
	var name, galaxy string
	if jobs[family] != nil {
		sb, ok := b.(structured.Board)
		if !ok {
			return closed, policy.ErrDenied
		}
		// familyFor already verified these exact read contracts.
		err = run.Dispatch(ctx, policy.Operation{Action: policy.Observe, Cost: policy.Cost{Known: true}}, func(ctx context.Context) error {
			switch family {
			case "the-realms":
				var page struct {
					Rulers []struct{ ID string }
					Next   string
				}
				if err := sb.StructuredCall(ctx, o.Game, "list_players", json.RawMessage(`{"after":"","limit":100}`), &page); err != nil {
					return err
				}
				if len(page.Rulers) != 1 || page.Next != "" {
					return errors.New("need one existing ruler or an exact --character ruler ID")
				}
				name = page.Rulers[0].ID
			case planetsID:
				var report captainReport
				if err := sb.StructuredCall(ctx, o.Game, "report", json.RawMessage("{}"), &report); err != nil {
					return err
				}
				name = report.captain()
			case "tradewars-go":
				var m manifest
				if err := sb.StructuredCall(ctx, o.Game, "get_ship", json.RawMessage("{}"), &m); err != nil {
					return err
				}
				name, o.Trade.Ship = m.Alias, m.Ship
			default:
				return errors.New("game requires separate registration permission")
			}
			return nil
		})
		if err != nil {
			return closed, err
		}
	} else {
		log, err := journal.Open(t)
		if err != nil {
			return closed, err
		}
		defer log.Close()
		stop := console.Decision{Stop: true}
		key := func(k string) console.Decision {
			return console.Decision{Keys: k, Op: policy.Operation{Action: policy.Play, Cost: policy.Cost{Known: true}}}
		}
		closed = console.Play(ctx, b, run, log, console.Options{MaxSteps: 12, Open: policy.Operation{Cost: policy.Cost{Known: true}}, Decide: func(_ context.Context, f console.Frame) console.Decision {
			switch family {
			case breID:
				var v realm
				if f.Prompt == "realm_menu" && json.Unmarshal(f.State, &v) == nil {
					name = v.Realm
				}
			case "thepit":
				var v pitView
				if f.Prompt == "town" && json.Unmarshal(f.State, &v) == nil && v.Menu == f.Prompt {
					name = v.Alias
				}
			case "usurper":
				var v dungeonPanel
				if f.Prompt == "main_street" && json.Unmarshal(f.State, &v) == nil {
					name = v.Name
				}
			case "lord":
				switch f.Prompt {
				case "realm_gate":
					return key("E")
				case "daily_news":
					return key("C")
				case "town_square", "red_dragon_inn", "forest":
					return key("V")
				case "more":
					if len(f.State) == 0 || string(f.State) == "null" {
						return key("\n")
					}
					var v lordStats
					if json.Unmarshal(f.State, &v) == nil && v.valid() {
						name = v.Name
					}
				}
			case "sre":
				if f.Prompt == "pause" {
					return key("\n")
				}
				var v sreView
				if json.Unmarshal(f.State, &v) != nil {
					return stop
				}
				if f.Prompt == "system_menu" && v.row("2", "Visit the Galaxy") != nil {
					galaxy = v.Galaxy
					return key("2")
				}
				if f.Prompt == "galaxy_menu" && v.Galaxy == galaxy && galaxy != "" {
					name = v.Empire
				}
			}
			return stop
		}})
		if closed.Pending || !closed.Closed || closed.Reason != console.Completed {
			return closed, errors.New("could not confirm an existing character and closed seat")
		}
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || o.Character != "" && o.Character != name || o.Galaxy != "" && o.Galaxy != galaxy {
		return closed, errors.New("no matching existing character. Check the game in the terminal")
	}
	o.Character, o.Galaxy = name, galaxy
	return closed, nil
}
