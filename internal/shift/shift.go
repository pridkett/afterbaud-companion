// Package shift runs one player-authorized job against a saved profile.
package shift

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/outbox"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
	"afterbaud-companion/internal/structured"
)

type Board interface {
	console.Board
	outbox.Board
	BoardDay(context.Context, string) (string, error)
	CheckIn(context.Context, string) (link.History, error)
}

type Options struct {
	daily                                     *dailyPlay
	Trade                                     TradeOptions
	Game, Character, Galaxy                   string
	FoodPlanetCredits, HoldShip               int
	Create, Resume, Heal, File, Deterministic bool
	BuyRegion, OmitPersona                    bool
	Started                                   func(id string) error
	Propose                                   func(string) error
	BeforeAction                              func(context.Context) error
	BoardDay                                  string
	CallMicros, SpendMicros                   int64
	Calls, Turns, RetreatHP                   int
	Duration                                  time.Duration
}

type adapter func(*session) console.Options

var games = map[string]adapter{}

func register(id string, a adapter) {
	if games[id] != nil || jobs[id] != nil {
		panic("duplicate shift adapter")
	}
	games[id] = a
}

// A daily command without either pricing flag has no currency cap.
// Single-objective and Night Shift jobs still require explicit pricing.
func (o Options) unpriced() bool {
	return o.daily != nil && !o.Deterministic && o.CallMicros == -1 && o.SpendMicros == 0
}

func (o Options) Validate() error {
	if (games[o.Game] == nil && jobs[o.Game] == nil) || strings.TrimSpace(o.Character) == "" {
		return errors.New("choose a supported -game and exact -character")
	}
	if o.HoldShip < 0 || o.HoldShip > 0 && o.Game != planetsID {
		return errors.New("-hold-ship requires a positive ship ID and -game kitty-planets")
	}
	if o.Game == "tradewars-go" {
		if err := o.validateTrade(); err != nil {
			return err
		}
	} else if o.Trade.Enabled {
		return errors.New("-trade requires -game tradewars-go")
	}
	if o.Game == "sre" {
		if strings.TrimSpace(o.Galaxy) == "" || strings.TrimSpace(o.Galaxy) != o.Galaxy || o.Create || o.Heal || o.FoodPlanetCredits < 0 {
			return errors.New("SRE requires an exact -galaxy and an existing empire, without -create or -heal, and a nonnegative credit cap")
		}
	} else if o.Galaxy != "" || o.FoodPlanetCredits != 0 {
		return errors.New("use -galaxy and -food-planet-credits only with sre")
	}
	if o.Game == breID {
		if o.Create || o.Heal || o.Resume && o.BuyRegion {
			return errors.New("use an existing BRE realm and authorize purchases only for a fresh year")
		}
	} else if o.BuyRegion {
		return errors.New("-buy-region requires native BRE")
	}
	pit := o.Game == "thepit" || o.Game == "thepit-go"
	if o.Heal && !pit || o.Resume && !pit && o.Game != breID ||
		o.Create && !pit && o.Game != "exultimate" && o.Game != "tradewars-go" && o.Game != "usurper" && o.Game != "usurper-go" {
		return errors.New("selected adapter does not support these registration, healing or resume options")
	}
	if o.Create && o.Resume {
		return errors.New("use -resume only for an existing fighter, without -create")
	}
	if o.daily == nil && (o.Duration <= 0 || o.Turns > 480) {
		return errors.New("use a positive duration and at most 480 turns per objective")
	}
	if o.Duration < 0 || o.Turns < 1 || o.RetreatHP < 0 || o.Calls < 0 || o.SpendMicros < 0 {
		return errors.New("use a positive turn count and nonnegative limits")
	}
	if !o.Deterministic && (o.Calls == 0 || !o.unpriced() && (o.CallMicros < 0 || o.CallMicros > o.SpendMicros)) {
		return errors.New("authorize at least one planning request with -call-micros, -spend-micros and -calls, or use -deterministic")
	}
	return nil
}

type Result struct {
	ID, Status, Recap, Report string
	Calls                     int
	Unconfirmed               bool
	Console                   console.Result
}

func (r Result) String() string {
	seat := "closure unconfirmed"
	if r.Console.Closed {
		seat = "seat closed"
	}
	if r.Console.Pending {
		seat += " (unresolved action, inspect journal)"
	}
	return fmt.Sprintf("Visit %s · %s · %s · %d steps · %d model calls · %s · %s", r.ID, r.Status, r.Recap, r.Console.Steps, r.Calls, seat, r.Report)
}

type session struct {
	opts      Options
	router    *model.Router
	board     Board
	run       *policy.Run
	book      *notebook.Book
	health    *int
	resources map[string]int
	result    Result
	next      string
}

func (s *session) choose(ctx context.Context, t model.Turn) (string, error) {
	if d := s.opts.daily; d != nil {
		if s.opts.Deterministic {
			return d.pick(t), nil
		}
		t.Style, t.Guide = d.strategy(), d.guide
		if !s.opts.OmitPersona && d.style == "persona" {
			t.Persona = d.character.Story()
		}
		if t.Stats == nil {
			t.Stats = make(map[string]int)
		}
		for k, v := range d.saved {
			t.Stats["saved_"+k] = v
		}
	}
	if s.opts.Deterministic {
		return t.Options[0], nil
	}
	if s.router.Remaining(model.Planning) == 0 {
		return "", model.ErrBudget
	}
	op := policy.Operation{Action: policy.Infer}
	if !s.opts.unpriced() {
		op.Cost = policy.Cost{Known: true, SpendMicros: s.opts.CallMicros}
	}
	var choice string
	err := s.run.Dispatch(ctx, op, func(ctx context.Context) error {
		seat, err := s.board.Presence(ctx, s.opts.Game)
		if err != nil || seat.Terminal || (jobs[s.opts.Game] == nil && !seat.Console) {
			return policy.ErrDenied
		}
		s.result.Calls++
		choice, err = s.router.Plan(ctx, t)
		return err
	})
	return choice, err
}

// Play holds the journal through checkout. Only trusted adapters supply
// keys, costs, model candidates and sanitized recap text.
func Play(ctx context.Context, b Board, p profile.Profile, o Options, router *model.Router) (Result, error) {
	var empty Result
	family := familyFor(b, o.Game)
	if family == "" {
		if o.Game == planetsID {
			return empty, errors.New("Kitty Planets requires compatible report and draft_hold tools. Check Player grants and update the worker before retrying")
		}
		return empty, errors.New("unsupported game or schema drift. Check companion scan")
	}
	// Validate family-specific permissions while preserving the actual
	// installation in policy, grants, journals, notes and checkouts.
	check := o
	check.Game = family
	if err := check.Validate(); err != nil {
		return empty, err
	}
	if !o.Deterministic && (router == nil || router.Remaining(model.Planning) == 0) {
		return empty, model.ErrBudget
	}
	board, account := b.Identity()
	if board != p.BoardID || account != p.AccountID || !slices.Contains(p.Games, o.Game) {
		return empty, policy.ErrDenied
	}
	// Playtest already applied any explicit daily timeout before discovery.
	if o.daily == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.Duration)
		defer cancel()
	}
	t := policy.Target{Board: board, Account: account, Game: o.Game, Character: CharacterKey(o.Galaxy, o.Character)}
	log, err := journal.Open(t)
	if err != nil {
		return empty, err
	}
	defer log.Close()
	if _, ok := log.Pending(); ok {
		return empty, journal.ErrPending
	}
	s := &session{opts: o, router: router, board: b}
	allowed := policy.Play | policy.Observe
	if o.Create {
		allowed |= policy.Register
	}
	if o.Heal || o.Trade.Enabled || o.BuyRegion || o.FoodPlanetCredits > 0 {
		allowed |= policy.Purchase
	}
	if !o.Deterministic {
		allowed |= policy.Infer
	}
	refresh := func(ctx context.Context) (policy.Authority, error) {
		if o.BeforeAction != nil {
			if err := o.BeforeAction(ctx); err != nil {
				return policy.Authority{}, err
			}
		}
		r, w, err := b.RefreshGrant(ctx, o.Game)
		if err != nil || !r || !w {
			return policy.Authority{}, policy.ErrDenied
		}
		return policy.Authority{Target: t, Mode: policy.Autonomous, Allowed: allowed, Read: r, Write: w, Health: s.health, Resources: s.resources}, nil
	}
	if _, err := refresh(ctx); err != nil {
		return empty, err
	}
	var history link.History
	if o.daily != nil {
		history = o.daily.history
		history.Day, err = b.BoardDay(ctx, o.Game)
	} else {
		history, err = b.CheckIn(ctx, o.Game)
	}
	if err != nil {
		return empty, err
	}
	if o.BoardDay != "" && history.Day != o.BoardDay {
		return empty, errors.New("board day changed before entry")
	}
	limits := policy.Limits{Turns: o.Turns, Duration: o.Duration, UntilCanceled: o.Duration == 0, Calls: o.Calls, SpendMicros: o.SpendMicros, AllowUnpricedInference: o.unpriced()}
	s.run, err = policy.New(policy.Task{Target: t, Mode: policy.Autonomous, Allowed: allowed, Limits: limits}, policy.Observe|policy.Play|policy.Register|policy.Purchase|policy.Infer, refresh)
	if err != nil {
		return empty, err
	}
	s.book, err = notebook.Open(p, o.Game, t.Character)
	if err != nil {
		return empty, err
	}
	previous, err := s.book.Prepare()
	if err != nil {
		return empty, err
	}

	if d := o.daily; d != nil {
		d.prepare(previous.Character)
		if o.Propose != nil {
			if err := o.Propose("Playing as " + d.strategy()); err != nil {
				return empty, err
			}
		}
	}
	proposal := propose(history, previous.Issues)
	if proposal != nil && o.Propose != nil {
		if err := o.Propose(proposal.label() + " Observe once during normal play."); err != nil {
			return empty, err
		}
	}
	s.result = Result{ID: rand.Text(), Status: "blocked", Report: "checkout unsaved"}
	if o.Started != nil {
		if err := o.Started(s.result.ID); err != nil {
			return empty, err
		}
	}
	var c console.Result
	if o.daily != nil {
		c = s.playDay(ctx, log, family)
	} else {
		c = s.play(ctx, log, family)
	}
	s.result.Console = c
	if c.Reason != console.Completed || c.Pending || !c.Closed {
		if family == "sre" && s.result.Status == "finished" {
			s.result.Recap = "Visit unconfirmed. Check saved spending before retrying."
		}
		if c.Steps > 0 {
			s.result.Status = "paused"
		}
		s.result.Recap = strings.TrimSpace(s.result.Recap + " " + c.Reason)
	}
	if s.result.Status != "finished" && s.next == "" {
		s.next = "Review the game and journal before authorizing another job."
	}
	v, err := s.visit(history)
	if err != nil {
		return s.result, err
	}
	outcome := proposal.assess(s.result, v)
	if outcome != "" {
		s.result.Recap = strings.TrimSpace(s.result.Recap + " " + outcome)
	}
	notes := notebook.Update{Recap: s.result.Recap, Issue: outcome}
	if previous.Goals == "" {
		notes.Goals = s.next
	}
	if c.Pending {
		notes.Issue = strings.TrimSpace(notes.Issue + " Unresolved action. Check the journal and seat before further play.")
	}
	err = s.book.Record(notes)
	checkoutErr := s.checkout(ctx, b, p, v)
	if s.result.Status != "finished" && !(o.daily != nil && o.daily.cleanPause) {
		err = errors.Join(err, errors.New("shift stopped before completion"))
	}
	return s.result, errors.Join(err, checkoutErr)
}

const (
	recoveredInput = "input recovered"
	stalledCounter = "counter did not decrease"
)

func (s *session) visit(history link.History) (report.Visit, error) {
	r := &s.result
	c := r.Console
	v := report.Visit{Day: history.Day, Game: s.opts.Game, Status: r.Status, Turns: c.Turns, Harness: "Afterbaud Companion"}
	if d := s.opts.daily; d != nil {
		v.Objectives = &d.completed
		if c.RecoveredInput {
			c.Problems = append(c.Problems, recoveredInput)
		}
		switch {
		case c.Turns != nil && *c.Turns == 0 && r.Status == "finished":
			v.Stop = "Daily allowance exhausted."
		case r.Status == "paused" && d.cleanPause:
			v.Stop = "Reached a limit or no safe move remained."
		case r.Status == "blocked" && len(c.Problems) == 0:
			v.Stop = "No confirmed playable objective."
		}
	}
	for _, reason := range c.Problems {
		problem := report.Problem{Tool: "console_input", Action: "send input", Expected: "ready prompt", Observed: "unknown error"}
		if !c.InputAttempted && c.Steps == 0 {
			problem.Tool, problem.Action = "open_console", "open console"
		}
		if jobs[s.opts.Game] != nil {
			problem.Tool, problem.Action, problem.Expected = "action", "submit action", "action receipt"
		}
		switch reason {
		case recoveredInput:
			problem = report.Problem{Tool: "console_input", Action: "send input", Expected: "ready prompt", Observed: "receipt after retry"}
		case stalledCounter:
			problem = report.Problem{Tool: "status", Action: "read state", Expected: "current state", Observed: "unchanged turn counter"}
		case structured.Unsupported:
			problem.Tool, problem.Action, problem.Expected, problem.Observed = "status", "read state", "current state", "schema mismatch"
		case structured.Invalid:
			problem.Tool, problem.Action, problem.Expected, problem.Observed = "status", "read state", "current state", "incomplete reply"
		case console.Busy:
			problem = report.Problem{Tool: "afterbaud_game_presence", Action: "check seat", Expected: "seat availability", Observed: "seat busy"}
		case console.Pending:
			problem.Observed = "no receipt"
		case console.Denied, console.GameEnded:
			problem.Observed = "access denied"
		case console.Unexpected:
			problem.Observed = "unexpected prompt"
		case console.Refused:
			problem.Observed = "repeated refusal"
		case console.Cancelled, "close failed":
			// The driver already recorded a separate close: <reason>
			// incident. The visit summary is not an input failure.
			continue
		default:
			if strings.HasPrefix(reason, "close: ") {
				problem.Tool, problem.Action, problem.Expected = "close_console", "close console", "seat released"
			}
		}
		for _, item := range history.Issues {
			if matches(item, problem) {
				problem.Previous = item.Previous
				break
			}
		}
		if err := v.Record(problem); err != nil {
			return report.Visit{}, err
		}
	}
	return v, nil
}

func (s *session) checkout(ctx context.Context, b Board, p profile.Profile, v report.Visit) error {
	r := &s.result
	c := r.Console
	mode := report.Preview
	if s.opts.File && c.Closed && !c.Pending {
		mode = report.File
	}
	if err := report.Save(p, r.ID, v, mode); err != nil {
		return err
	}
	r.Report = "checkout saved for preview"
	if mode == report.Preview {
		return nil
	}
	if s.opts.daily != nil && ctx.Err() == context.DeadlineExceeded {
		delivery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		ctx = delivery
	}
	status, err := outbox.Submit(ctx, b, p, r.ID)
	if err != nil {
		r.Unconfirmed = true
		r.Report = fmt.Sprintf("checkout unconfirmed (%d/%d)", status.Filed, status.Total)
		return err
	}
	r.Report = "checkout verified"
	return nil
}
