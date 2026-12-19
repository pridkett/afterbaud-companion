package link

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"afterbaud-companion/internal/model"
)

type page struct {
	model.Scene
	Revision  string `json:"revision"`
	Control   string `json:"control"`
	Unchanged bool   `json:"unchanged"`
}

func (p page) eligible() bool {
	return p.Question != "" && p.Panel != "" && p.Panel != "private" && (p.Control == "tips" || p.Control == "shared" || p.Control == "human")
}

// Match a complete family of inputs. The two workers have different
// revision semantics, including for identical questions.
func (b *Board) tipFamily(game string) string {
	schema := func(suffix string) []byte { return b.GameSchema(game, suffix) }
	advise := fields{"action_id": "string", "expected_revision": "string", "text": "string"}
	if !advise.check(schema("advise"), true, "action_id", "expected_revision", "text") {
		return ""
	}
	wait := fields{"events": "array", "since": "string", "timeout_ms": "integer"}
	if game != "exultimate" && (fields{}).check(schema("look"), true) && wait.check(schema("wait"), true, "since") {
		return "kitty-planets"
	}
	wait["grid"] = "boolean"
	look := fields{"grid": "boolean", "since": "string", "page": "integer"}
	if game != "kitty-planets" && look.check(schema("look"), true) && wait.check(schema("wait"), true, "since", "timeout_ms") {
		return "exultimate"
	}
	return ""
}

func (b *Board) advisor(game string) (string, error) {
	family := b.tipFamily(game)
	if !b.hasRight(game, "read") || !b.hasRight(game, "write") || family == "" {
		return "", errors.New("need Player read and write grants and compatible advice tools. Check companion scan")
	}
	return family, nil
}

// ListenGames checks discovery metadata without opening a game.
func (b *Board) ListenGames() []string {
	var ids []string
	for _, g := range b.games {
		if _, err := b.advisor(g.ID); err == nil {
			ids = append(ids, g.ID)
		}
	}
	return ids
}

func (b *Board) readPage(ctx context.Context, game string) (page, error) {
	var p page
	e := b.call(ctx, b.gameTool(game, "look"), map[string]any{}, &p)
	if e == nil && p.Revision == "" {
		e = errors.New("missing scene revision")
	}
	return p, e
}

func (b *Board) sendTip(ctx context.Context, game, revision, tip string) error {
	id := rand.Text()
	var receipt struct {
		ID     string `json:"action_id"`
		Result string `json:"result"`
	}
	err := b.call(ctx, b.gameTool(game, "advise"), map[string]string{"action_id": id, "expected_revision": revision, "text": tip}, &receipt)
	if err != nil || receipt.ID != id || receipt.Result != "advised" {
		return errors.New("tip unconfirmed. Check the game before restarting")
	}
	return nil
}

// Listen is a foreground, advice-only loop. Wait results can be deltas.
// Fetch the full visible page before inference and recheck before posting.
// A missing seat or ambiguous receipt stops the run, with no automatic replay.
func (b *Board) Listen(ctx context.Context, game string, m *model.Router, limit int, notice func(string)) error {
	remaining := m.Remaining(model.Hints)
	if remaining > 0 && (limit == 0 || remaining < limit) {
		limit = remaining
	}
	if remaining == 0 {
		return model.ErrBudget
	}
	m = m.WithBoardKey(b.UsesKey)
	family, err := b.advisor(game)
	if err != nil {
		return err
	}
	p, err := b.readPage(ctx, game)
	if err != nil {
		return err
	}
	notice("Listening for /ask. Press Ctrl+C to stop.")
	for unlimited := limit == 0; unlimited || limit > 0; {
		if p.eligible() {
			skill, err := b.Skill(ctx, game)
			if err != nil {
				return err
			}
			p.Stats = nil
			before := m.Calls(model.Hints)
			tip, err := m.GuidedHint(ctx, family, p.Scene, skill, limit)
			if !unlimited {
				limit -= m.Calls(model.Hints) - before
			}
			if err != nil {
				return err
			}
			fresh, err := b.readPage(ctx, game)
			if err != nil {
				return err
			}
			// Planets issues a new revision even for identical questions.
			same := family != "kitty-planets" || fresh.Revision == p.Revision
			if same && fresh.eligible() && fresh.Question == p.Question {
				if err := b.sendTip(ctx, game, fresh.Revision, tip); err != nil {
					return err
				}
				notice("Private tip acknowledged.")
				if !unlimited && limit == 0 {
					break
				}
				p, err = b.readPage(ctx, game)
				if err != nil {
					return err
				}
			} else {
				p = fresh
				notice("Question changed or hidden. Discarded reply.")
			}
			continue
		}
		started := time.Now()
		var update page
		if err := b.call(ctx, b.gameTool(game, "wait"), map[string]any{"since": p.Revision, "timeout_ms": 8000, "events": []string{"lines", "panel"}}, &update); err != nil {
			return err
		}
		if !update.Unchanged {
			if update.Question != "" {
				p, err = b.readPage(ctx, game)
				if err != nil {
					return err
				}
			} else {
				p = update
			}
		}
		// A noisy scene must not spin requests at frame rate.
		if pause := 500*time.Millisecond - time.Since(started); pause > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
	}
	notice("Model call limit reached.")
	return nil
}
