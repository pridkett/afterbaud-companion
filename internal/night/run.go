package night

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
	"afterbaud-companion/internal/shift"
)

var ErrPaused = errors.New("Night Shift paused. Inspect night status before manual resume")

type Plan struct {
	Player      profile.Profile
	ProfileName string
	Jobs        []shift.Options
	Digest      string
	Planner     *model.Router
}

type runner struct {
	Plan
	budget int
	board  shift.Board
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
	play   func(context.Context, shift.Board, profile.Profile, shift.Options, *model.Router) (shift.Result, error)
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Run holds one slot for the entire queue, even across profiles. A single
// serial worker fits every positive board, account and credential limit.
func (p Plan) Run(ctx context.Context, date string) error {
	lock, err := ledger.Open("night-worker", ledger.Digest([]byte(p.Player.BoardID)))
	if err != nil {
		return err
	}
	defer lock.Close()
	if len(p.Jobs) == 0 || p.Digest == "" {
		return errors.New("provide a Night Shift plan")
	}
	if err := recoverRun(p.Player); err != nil {
		return err
	}
	if err := p.priority(ctx); err != nil {
		return err
	}
	b, err := link.ConnectNight(ctx, p.Player)
	if err != nil {
		return err
	}
	defer b.Close()
	if p.Planner != nil {
		p.Planner = p.Planner.WithBoardKey(b.UsesKey)
	}
	for _, o := range p.Jobs {
		if shift.Solo(b, o.Game) == "" {
			return errors.New("unsupported Night Shift installation. Check scan")
		}
		read, write, err := b.RefreshGrant(ctx, o.Game)
		if err != nil {
			return err
		}
		if !read || !write {
			return errors.New("Night Shift needs Player read and write access")
		}
	}
	r := runner{Plan: p, board: b, now: time.Now, wait: wait, play: shift.Play}
	return r.run(ctx, date)
}

// Only the board worker lock holder can declare a running job interrupted.
// Never infer from an empty seat that an attempted visit spent no turns.
func recoverRun(p profile.Profile) error {
	s, err := state(p, func(s *record) error {
		for i, j := range s.Jobs {
			if j.State == "running" {
				s.Jobs[i].State = "interrupted"
				s.Jobs[i].Report = "checkout unknown"
				s.Jobs[i].Recap = "Check journal, seat and checkout before resume. No automatic replay."
				s.Pause = "interrupted visit"
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.Pause != "" {
		return ErrPaused
	}
	return nil
}

func (p Plan) priority(ctx context.Context) error {
	status, err := service.Control(ctx, p.ProfileName, "status")
	if err != nil {
		return err
	}
	if status == "thinking" {
		return p.pause("private question in progress")
	}
	return nil
}

func (p Plan) pause(reason string) error {
	_, err := state(p.Player, func(s *record) error {
		if s.Pause == "" {
			s.Pause = reason
		}
		return nil
	})
	if err != nil {
		return err
	}
	return ErrPaused
}

func (r runner) run(ctx context.Context, date string) error {
	if r.Planner != nil {
		r.budget = r.Planner.Remaining(model.Planning)
	}
	day, err := r.board.BoardDay(ctx, r.Jobs[0].Game)
	if err != nil {
		return err
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return errors.New("invalid board day")
	}
	_, err = state(r.Player, func(s *record) error {
		if s.Pause != "" {
			return ErrPaused
		}
		if day < s.Day {
			return errors.New("board clock moved backward")
		}
		if date != "" && date <= s.Scheduled {
			return errors.New("schedule date already used")
		}
		if day > s.Day {
			s.ID, s.Day, s.Plan = rand.Text(), day, r.Digest
			s.Jobs = nil
			for _, o := range r.Jobs {
				s.Jobs = append(s.Jobs, Job{Game: o.Game, State: "queued", Resume: o.Resume, DraftHold: o.HoldShip > 0})
			}
		} else if s.Plan != r.Digest || len(s.Jobs) != len(r.Jobs) {
			return errors.New("use the same plan for this board day")
		}
		if date != "" {
			s.Scheduled = date
		}
		return nil
	})
	if err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s, err := Read(r.Player)
		if err != nil {
			return err
		}
		if s.Pause != "" {
			return ErrPaused
		}
		i, delay := next(s.Jobs, r.now())
		if i < 0 {
			return nil
		}
		if delay > time.Minute {
			return r.pause("local clock moved backward during backoff")
		}
		if delay > 0 {
			// Only an unopened, occupied installation is eligible for backoff.
			if err := r.wait(ctx, min(delay, time.Second)); err != nil {
				return err
			}
			continue
		}
		if err := r.priority(ctx); err != nil {
			return err
		}
		if err := r.visit(ctx, s, i); err != nil {
			return err
		}
	}
}

func next(jobs []Job, now time.Time) (int, time.Duration) {
	index := -1
	var delay time.Duration
	for i, j := range jobs {
		if !j.waiting() {
			continue
		}
		if !j.RetryAt.After(now) {
			return i, 0
		}
		if index < 0 || j.RetryAt.Sub(now) < delay {
			index, delay = i, j.RetryAt.Sub(now)
		}
	}
	return index, delay
}

func (r runner) visit(ctx context.Context, s Status, i int) error {
	o := r.Jobs[i]
	busy := false
	for _, game := range r.Player.Games {
		seat, err := r.board.Presence(ctx, game)
		if err != nil {
			return err
		}
		if seat.Terminal {
			return r.pause("player at terminal")
		}
		if seat.Console {
			return r.pause("existing console. Check seat before resume")
		}
		if game == o.Game && seat.Occupied {
			busy = true
		}
	}
	if busy {
		_, err := state(r.Player, func(s *record) error {
			j := &s.Jobs[i]
			if !j.waiting() {
				return nil
			}
			j.Attempts++
			j.State = "busy"
			if j.Attempts >= 3 {
				j.State = "skipped"
				j.Recap = "still busy"
				return nil
			}
			j.RetryAt = r.now().Add(time.Duration(j.Attempts) * 30 * time.Second)
			return nil
		})
		return err
	}
	if !o.Deterministic {
		if r.Planner == nil {
			return model.ErrBudget
		}
		remaining := r.budget
		// Preserve the profile cap when a restarted process reloads its router.
		for _, job := range s.Jobs {
			remaining -= max(job.Calls, job.Reserved)
		}
		if remaining <= 0 {
			return r.pause("planning budget spent")
		}
		o.Calls = min(remaining, o.Calls)
	}
	o.BoardDay = s.Day
	o.BeforeAction = func(ctx context.Context) error {
		st, err := Read(r.Player)
		if err != nil {
			return err
		}
		if st.Pause != "" || st.ID != s.ID {
			return ErrPaused
		}
		if err := r.priority(ctx); err != nil {
			return err
		}
		day, err := r.board.BoardDay(ctx, o.Game)
		if err != nil {
			return err
		}
		if day != s.Day {
			return errors.New("board day changed")
		}
		return nil
	}
	o.Started = func(id string) error {
		_, err := state(r.Player, func(st *record) error {
			j := &st.Jobs[i]
			if st.Pause != "" || st.ID != s.ID || !j.waiting() {
				return ErrPaused
			}
			j.State, j.Visit = "running", id
			if !o.Deterministic {
				j.Reserved = o.Calls
			}
			return nil
		})
		return err
	}
	result, playErr := r.play(ctx, r.board, r.Player, o, r.Planner)
	if result.ID == "" {
		return playErr
	}
	_, err := state(r.Player, func(st *record) error {
		j := &st.Jobs[i]
		j.State, j.Recap, j.Report = result.Status, result.Recap, result.Report
		j.Calls, j.Reserved, j.Turns = result.Calls, 0, result.Console.Turns
		switch {
		case result.Console.Pending || !result.Console.Closed:
			st.Pause = "unresolved action or seat. Check journal and game"
		case result.Unconfirmed:
			j.State = "unconfirmed"
			st.Pause = "resolve checkout in outbox"
		case playErr != nil || result.Status != "finished":
			if st.Pause == "" {
				st.Pause = "review visit before continuing"
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return playErr
}
