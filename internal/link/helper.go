package link

import (
	"context"
	"crypto/rand"
	"errors"
	randv2 "math/rand/v2"
	"slices"
	"time"

	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
)

const (
	registerTool = "afterbaud_companion_register"
	syncTool     = "afterbaud_companion_sync"
	replyTool    = "afterbaud_companion_reply"
	leaveTool    = "afterbaud_companion_leave"
)

var errLegacy = errors.New("board lacks private companion tools. Use listen explicitly for Exultimate or Kitty Planets tips")

type Helper struct {
	Profile    profile.Profile
	Name       string
	Model      *model.Router
	gate       retryGate
	OnActivity func(game, source string)
	Local      LocalQuestions
	lastPlanet map[string]string
}

type leaseRef struct {
	Version  int    `json:"version"`
	Instance string `json:"instance_id"`
	Lease    string `json:"lease"`
}

type update struct {
	leaseRef
	Games   []string   `json:"games"`
	Cursor  string     `json:"cursor"`
	Renew   int        `json:"renew_seconds"`
	Expires int        `json:"expires_seconds"`
	Events  []question `json:"events"`
}

type question struct {
	Cursor     string      `json:"cursor"`
	Task       *proposal   `json:"task,omitempty"`
	Kind       string      `json:"kind"`
	Game       string      `json:"game"`
	Invite     string      `json:"invite"`
	Generation uint64      `json:"generation"`
	ID         string      `json:"question_id"`
	Mode       string      `json:"mode"`
	Text       string      `json:"text"`
	Scene      model.Scene `json:"context"`
	TTL        int         `json:"ttl_seconds"`
	deadline   time.Time
}

// Serve retains the run budget, rate limit and last Planets revisions across connections.
// Every attempt rechecks the account and registers a fresh, uninvited helper.
func (h *Helper) Serve(ctx context.Context, status func(string)) error {
	backoff := time.Second
	for ctx.Err() == nil {
		if h.Model.Remaining(model.Hints) == 0 {
			status("away (budget exhausted)")
			<-ctx.Done()
			return ctx.Err()
		}
		if wait := h.gate.delay(); wait > 0 {
			status("away (rate limited)")
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		status("connecting")
		attempt, cancel := context.WithTimeout(ctx, 15*time.Second)
		b, err := connectProfile(attempt, h.Profile, &h.gate)
		cancel()
		if err == nil {
			err = b.serveLease(ctx, h, func(state string) {
				backoff = time.Second
				status(state)
			})
			b.Close()
		}
		if errors.Is(err, ErrIdentity) || errors.Is(err, ErrOperator) || errors.Is(err, errLegacy) {
			return err
		}
		if ctx.Err() != nil || h.Model.Remaining(model.Hints) == 0 {
			continue
		}
		status("away (reconnecting)")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff + randv2.N(backoff/4)):
		}
		backoff = min(24*time.Second, backoff*2)
	}
	return ctx.Err()
}

func (b *Board) callHelper(ctx context.Context, tool string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return b.call(ctx, tool, in, out)
}

func (b *Board) serveLease(ctx context.Context, h *Helper, status func(string)) error {
	if !b.bridge() {
		return errLegacy
	}
	var games []string
	for _, id := range h.Profile.Games {
		if b.hasRight(id, "read") {
			games = append(games, id)
		}
	}
	if len(games) == 0 {
		return errors.New("no authorized games in this profile")
	}
	var u update
	if err := b.callHelper(ctx, registerTool, map[string]any{"version": 1, "name": h.Name, "games": games}, &u); err != nil {
		return err
	}
	ref := u.leaseRef
	if ref.Version != 1 || ref.Instance == "" || ref.Lease == "" {
		return errors.New("invalid companion lease")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		// A lost connection or rate limit may prevent departure. The board
		// expires this specific instance independently. Never close a console.
		_ = b.call(cleanup, leaveTool, ref, &struct{}{})
	}()
	router := h.Model.WithBoardKey(b.UsesKey)
	// Start local questions only for a verified registration. Join before
	// closing the connection or allowing the controller to switch models.
	if !sameGames(games, u.Games) {
		return errors.New("unexpected game registration")
	}
	localCtx, cancelLocal := context.WithCancel(ctx)
	localDone := make(chan struct{})
	go func() { defer close(localDone); b.localLoop(localCtx, h, router, games) }()
	defer func() { cancelLocal(); <-localDone }()
	ack := ""
	var active *job
	defer func() {
		if active != nil {
			active.stop()
		}
	}()
	state := "available"
	for {
		if u.leaseRef != ref || u.Cursor == "" || u.Renew < 1 || u.Expires <= u.Renew || !sameGames(games, u.Games) {
			return errors.New("invalid lease update")
		}
		// Leave waiting questions on the board. An invitation can disappear
		// while another inference runs or its answer is being delivered.
		busy := active != nil
		if busy {
			for _, q := range u.Events {
				if active.q.Invite == q.Invite && (active.q.ID != q.ID || active.q.Generation != q.Generation) {
					active.stop()
					h.activity(active.q.Game, "Question replaced")
					active = nil
					break
				}
			}
		}
		if active != nil {
			select {
			case <-active.done:
				answer, accepted, source := active.answer, active.accepted, active.source
				q := active.q
				active.cancel()
				active = nil
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if time.Now().Before(q.deadline) {
					if answer == "" {
						answer = "Unable to generate a hint. Please ask again later."
					}
					// A withdrawn question can race delivery. Discard that
					// answer and let sync validate the lease for other invites.
					err := b.deliver(ctx, ref, q, answer, accepted)
					if q.Task == nil {
						if err != nil {
							source = "Board did not confirm delivery"
						}
						h.activity(q.Game, source)
					} else {
						h.activity(q.Game, "Task processed")
					}
					if err != nil && !errors.Is(err, errDeclined) {
						return err
					}
				} else {
					h.activity(q.Game, "Request expired")
				}
			default:
			}
		}
		// The terminal still needs the lease to collect the last reply.
		// Stay away when spent, renewing at the board heartbeat interval.
		spent := active == nil && router.Remaining(model.Hints) == 0
		if !busy {
			ack = u.Cursor
			if !spent {
				for _, q := range u.Events {
					if !q.supported() || (q.Task != nil && !b.taskBridge()) || !b.Enabled(q.Game) || !slices.Contains(u.Games, q.Game) ||
						q.Invite == "" || q.ID == "" || q.Generation == 0 || q.TTL <= 0 || q.TTL > 3600 {
						continue
					}
					if q.Cursor != "" {
						ack = q.Cursor
					} else if len(u.Events) > 1 {
						return errors.New("missing question cursor")
					}
					q.deadline = time.Now().Add(time.Duration(q.TTL) * time.Second)
					h.activity(q.Game, "Thinking")
					active = b.startHint(ctx, router, q)
					break
				}
			}
		}
		u.Events = nil
		next := "available"
		if active != nil {
			next = "thinking"
		} else if spent {
			next = "away"
		}
		// Acknowledge new events and advertise a state change immediately.
		// Otherwise short polls renew independently of the inference goroutine.
		if next == state {
			var ready <-chan struct{}
			if active != nil {
				ready = active.done
			}
			delay := time.Duration(u.Renew) * time.Second
			if !spent {
				delay = min(delay, 1500*time.Millisecond+randv2.N(500*time.Millisecond))
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready: // Sync once for replacements before delivery.
			case <-time.After(delay):
			}
		}
		state = next
		request := struct {
			leaseRef
			Status string `json:"status"`
			Cursor string `json:"cursor"`
		}{ref, state, ack}
		u = update{}
		if err := b.callHelper(ctx, syncTool, request, &u); err != nil {
			return err
		}
		if spent {
			status("away (budget exhausted)")
		} else {
			status(state)
		}
	}
}

type job struct {
	q        question
	cancel   context.CancelFunc
	done     chan struct{}
	answer   string
	source   string
	accepted bool
}

func (b *Board) startHint(ctx context.Context, r *model.Router, q question) *job {
	ctx, cancel := context.WithDeadline(ctx, q.deadline)
	j := &job{q: q, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(j.done)
		select {
		case b.hintSlot <- struct{}{}:
			defer func() { <-b.hintSlot }()
		case <-ctx.Done():
			return
		}
		if q.Task != nil {
			j.answer = "Declined this task."
			if q.supported() && r.Consider(ctx, q.Task.Operation, q.Scene.Objects[0]) {
				j.accepted = true
				j.answer = "Ready for the game to recheck this task."
			}
			return
		}
		scene := q.Scene
		scene.Stats = nil
		scene.Question = q.Text
		if scene.Panel == "" {
			// Board questions and older doors can both lack a scene.
			// Never assume a location or forward panel-less objects.
			scene = model.Scene{Question: q.Text, Panel: "private question"}
		}
		// Keep the older local stat shortcut only for workers without a skill.
		// A skill-enabled question always reaches the model and its tools.
		if b.gameTool(q.Game, skillTool) == "" {
			if reply := b.playerAdvice(ctx, q.Game, &scene); reply != "" {
				j.source = "Player stats / no model call"
				if len(scene.Stats) == 0 {
					j.source = "Stats unavailable / no model call"
				}
				j.answer = reply
				return
			}
		}
		skill, err := b.Skill(ctx, q.Game)
		if err != nil {
			j.source = "Game skill unavailable"
			return
		}
		j.source = "Model error"
		answer, err := r.GuidedHint(ctx, q.Game, scene, skill, r.Remaining(model.Hints))
		if err == nil {
			j.source = "Model reply"
			if len(scene.Stats) > 0 {
				j.source = "Model reply with player stats"
			}
			j.answer = answer
		} else if errors.Is(err, context.DeadlineExceeded) {
			j.answer = "Model timed out. Check the model endpoint with companion model check."
		} else {
			j.answer = "Model request failed. Run companion model check for endpoint details."
		}
	}()
	return j
}

func (j *job) stop() {
	j.cancel()
	<-j.done
}

func (b *Board) deliver(ctx context.Context, ref leaseRef, q question, text string, accepted bool) error {
	var task *proposal
	if accepted {
		if !q.supported() || q.Task == nil {
			return errDeclined
		}
		read, write, err := b.RefreshGrant(ctx, q.Game)
		if err != nil || !read || !write {
			return errDeclined
		}
		task = q.Task
	}
	id := rand.Text()
	request := struct {
		leaseRef
		Invite     string    `json:"invite"`
		Generation uint64    `json:"generation"`
		Question   string    `json:"question_id"`
		Reply      string    `json:"reply_id"`
		Text       string    `json:"text"`
		Task       *proposal `json:"task,omitempty"`
	}{ref, q.Invite, q.Generation, q.ID, id, text, task}
	var out struct {
		Version  int    `json:"version"`
		Reply    string `json:"reply_id"`
		Question string `json:"question_id"`
		Receipt  string `json:"receipt"`
	}
	ctx, cancel := context.WithDeadline(ctx, q.deadline)
	defer cancel()
	if err := b.callHelper(ctx, replyTool, request, &out); err != nil {
		return err
	}
	if out.Version != 1 || out.Reply != id || out.Question != q.ID || out.Receipt == "" {
		return errors.New("unconfirmed private reply")
	}
	return nil
}

func sameGames(requested, registered []string) bool {
	if len(requested) != len(registered) {
		return false
	}
	for _, id := range requested {
		if !slices.Contains(registered, id) {
			return false
		}
	}
	return true
}
