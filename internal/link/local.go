package link

import (
	"context"
	"errors"
	"time"

	"afterbaud-companion/internal/model"
)

// Local questions stay inside the dashboard process. The active lease
// owns the connection, hints model and cancellation on pause or switch.
type LocalQuestions chan *localRequest

type localRequest struct {
	text   string
	done   chan struct{}
	answer string
	err    error
}

func (qs LocalQuestions) Ask(ctx context.Context, text string) (string, error) {
	req := localRequest{text: text, done: make(chan struct{})}
	select {
	case qs <- &req:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(3 * time.Second):
		return "", errors.New("helper unavailable or busy")
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-req.done:
		return req.answer, req.err
	}
}

// Run alongside lease renewal. Idle polls only inspect pending /ask pages
// on workers with the Planets contract. Exultimate uses invitations.
func (b *Board) localLoop(ctx context.Context, h *Helper, router *model.Router, games []string) {
	var planets []string
	for _, id := range games {
		if family, err := b.advisor(id); err == nil && family == "kitty-planets" {
			planets = append(planets, id)
		}
	}
	var poll <-chan time.Time
	if len(planets) > 0 {
		timer := time.NewTicker(2 * time.Second)
		defer timer.Stop()
		poll = timer.C
	}
	next := 0
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-h.Local:
			select {
			case b.hintSlot <- struct{}{}:
			case <-ctx.Done():
				req.err = ctx.Err()
				close(req.done)
				return
			}
			h.activity("Companion", "Thinking")
			req.answer, req.err = b.Ask(ctx, router, "", req.text)
			if req.err != nil {
				h.activity("Companion", "Question unavailable")
			} else {
				h.activity("Companion", "Private reply")
			}
			<-b.hintSlot
			close(req.done)
		case <-poll:
			if router.Remaining(model.Hints) == 0 {
				continue
			}
			select {
			case b.hintSlot <- struct{}{}:
				id := planets[next]
				next = (next + 1) % len(planets)
				b.planetQuestion(ctx, h, router, id)
				<-b.hintSlot
			default: // Leave the request in the game until available.
			}
		}
	}
}

func (h *Helper) activity(game, source string) {
	if h.OnActivity != nil {
		h.OnActivity(game, source)
	}
}

func (b *Board) planetQuestion(ctx context.Context, h *Helper, r *model.Router, id string) {
	p, err := b.readPage(ctx, id)
	if err != nil || !p.eligible() || p.Revision == h.lastPlanet[id] {
		return
	}
	read, write, err := b.RefreshGrant(ctx, id)
	if err != nil || !read || !write {
		return
	}
	// A lost receipt or reconnect must never replay a question.
	if h.lastPlanet == nil {
		h.lastPlanet = make(map[string]string)
	}
	h.lastPlanet[id] = p.Revision
	h.activity(id, "Thinking")
	skill, err := b.Skill(ctx, id)
	if err != nil {
		h.activity(id, "Game guide unavailable")
		return
	}
	p.Stats = nil
	tip, err := r.GuidedHint(ctx, "kitty-planets", p.Scene, skill, 0)
	if err != nil {
		h.activity(id, "Model unavailable")
		return
	}
	read, write, err = b.RefreshGrant(ctx, id)
	if err != nil || !read || !write {
		h.activity(id, "Access changed")
		return
	}
	fresh, err := b.readPage(ctx, id)
	if err != nil || !fresh.eligible() || fresh.Revision != p.Revision || fresh.Question != p.Question {
		h.activity(id, "Question changed")
		return
	}
	if err := b.sendTip(ctx, id, fresh.Revision, tip); err != nil {
		h.activity(id, "Tip unconfirmed")
		return
	}
	h.activity(id, "Private tip acknowledged")
}
