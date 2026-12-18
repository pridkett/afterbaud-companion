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

// Listen is a foreground, advice-only loop. Wait results can be deltas.
// Fetch the full visible page before inference and recheck before posting.
// A missing seat or ambiguous receipt stops the run, with no automatic replay.
func (b *Board) Listen(ctx context.Context, game string, m *model.Router, limit int, notice func(string)) error {
	limit = min(limit, m.Remaining(model.Hints))
	if limit < 1 {
		return model.ErrBudget
	}
	m = m.WithBoardKey(b.UsesKey)
	prefix, err := b.advisor(game)
	if err != nil {
		return err
	}
	read := func() (page, error) {
		var p page
		e := b.call(ctx, prefix+"look", map[string]any{}, &p)
		if e == nil && p.Revision == "" {
			e = errors.New("missing scene revision")
		}
		return p, e
	}
	p, err := read()
	if err != nil {
		return err
	}
	notice("Listening for /ask. Press Ctrl+C to stop.")
	for limit > 0 {
		if p.eligible() {
			limit--
			tip, err := m.GameHint(ctx, game, p.Scene)
			if err != nil {
				return err
			}
			fresh, err := read()
			if err != nil {
				return err
			}
			// Planets issues a new revision even for identical questions.
			same := game != "kitty-planets" || fresh.Revision == p.Revision
			if same && fresh.eligible() && fresh.Question == p.Question {
				id := rand.Text()
				var receipt struct {
					ID     string `json:"action_id"`
					Result string `json:"result"`
				}
				err = b.call(ctx, prefix+"advise", map[string]string{"action_id": id, "expected_revision": fresh.Revision, "text": tip}, &receipt)
				if err != nil || receipt.ID != id || receipt.Result != "advised" {
					return errors.New("tip unconfirmed. Check the game before restarting")
				}
				notice("Private tip acknowledged.")
				if limit == 0 {
					break
				}
				p, err = read()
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
		if err := b.call(ctx, prefix+"wait", map[string]any{"since": p.Revision, "timeout_ms": 8000, "events": []string{"lines", "panel"}}, &update); err != nil {
			return err
		}
		if !update.Unchanged {
			if update.Question != "" {
				p, err = read()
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
