// Package console drives a single newly acquired, stepped text console.
// Only a trusted game adapter may interpret prompts or select keys and costs.
package console

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/policy"
)

type Board interface {
	Identity() (string, string)
	RefreshGrant(context.Context, string) (bool, bool, error)
	Presence(context.Context, string) (link.Seats, error)
	GameSchema(string, string) json.RawMessage
	ConsoleCall(context.Context, string, string, json.RawMessage, any) error
}

// Frame includes the entire compact transcript and game-specific details.
// Treat its contents as untrusted and private. Do not mutate it.
type Frame struct {
	Session, Prompt, Text, Reason string
	Step                          int
	Ready, Done                   bool
	State, Round, Summary         json.RawMessage
	Default, Max, Required        *int
	UnconsumedKeys                string `json:"unconsumed_keys"`
}

type Options struct {
	// Include Register for a potentially creating open. Without it, the
	// installed game must support an atomic existing_only open.
	Open policy.Operation
	// RegisterOnly requires a fresh seat that cannot enter an existing
	// character. Permit a single printable registration line per field.
	RegisterOnly bool
	MaxSteps     int
	Decide       func(context.Context, Frame) Decision
	// Completed may confirm an expected terminal receipt, such as a fatal
	// combat round. It can never supply another key.
	Completed func(Frame) bool
}

// Decision answers exactly one recognized prompt. Stop closes the session.
// Return the zero value at an unexpected decision. Use a game-specific quit
// key for normal exit. Numeric lines are only for known quantity fields.
type Decision struct {
	Keys  string
	Op    policy.Operation
	Stop  bool
	Turns *int
}

// Result never includes a session identifier, text, keys or remote errors.
type Result struct {
	Reason          string
	Problems        []string
	Steps           int
	Unconsumed      int // Number of discarded keys, never their contents.
	Turns           *int
	Closed, Pending bool
	RetryAfter      time.Duration
	// Explicit tool evidence. Steps can include a terminal frame, and
	// a closed seat need not have needed a close_console call.
	OpenReady, InputReady, CloseAck      bool
	InputAttempted, StateRead, ActionAck bool
	RecoveredInput                       bool // A missing or pending reply required an acknowledged replay.
}

const (
	Completed  = "completed"
	GameEnded  = "game ended"
	Busy       = "busy"
	Denied     = "denied"
	Unexpected = "unexpected prompt"
	Cancelled  = "cancelled"
	Pending    = "unresolved action"
	Refused    = "refused"
)

type player struct {
	board         Board
	run           *policy.Run
	log           *journal.Journal
	game, session string
	compact       map[string]bool
	result        Result
}

// Play never resumes an existing session or retries an old journal entry.
// The caller holds the character journal for the entire job.
func Play(ctx context.Context, board Board, run *policy.Run, log *journal.Journal, opts Options) Result {
	p := player{board: board, run: run, log: log}
	p.result.Reason = p.play(ctx, opts)
	if p.session != "" && !p.result.Closed && !p.result.Pending {
		// Cancellation stops gameplay immediately. Only a bounded, authorized
		// hangup of our own seat may outlive the calling context.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		closed, problem := p.call(cleanup, closeTool, policy.Operation{Cost: policy.Cost{Known: true}}, map[string]any{"session": p.session})
		// A closed seat can still mean the worker discarded a private
		// snapshot. Never report a successful visit for a failed save.
		if problem == "" {
			switch closed.Reason {
			case "world_changed", "world_busy", "save_error", "error":
				problem = closed.Reason
			}
		}
		p.result.CloseAck = problem == ""
		if problem != "" {
			p.result.Problems = append(p.result.Problems, "close: "+problem)
			if p.result.Reason == Completed {
				p.result.Reason = "close failed"
			}
		}
	}
	if p.result.Reason != Completed {
		p.result.Problems = append(p.result.Problems, p.result.Reason)
	}
	if p.result.Reason == Busy || p.result.Reason == Refused {
		p.result.RetryAfter = 30 * time.Second
	}
	return p.result
}

func (p *player) play(ctx context.Context, opts Options) string {
	if p.board == nil || p.run == nil || p.log == nil || opts.Decide == nil || opts.MaxSteps < 1 || opts.MaxSteps > 512 {
		return Denied
	}
	target := p.run.Target()
	b, a := p.board.Identity()
	if target != p.log.Target() || b != target.Board || a != target.Account {
		return Denied
	}
	p.game = target.Game
	if _, p.result.Pending = p.log.Pending(); p.result.Pending {
		return Pending
	}
	existing := opts.Open.Action&policy.Register == 0
	p.compact = make(map[string]bool)
	if existing && opts.RegisterOnly || !supported(p.board, p.game, existing, opts.RegisterOnly, p.compact) {
		return "unsupported console schema"
	}
	args := map[string]any{"new_only": true}
	if opts.RegisterOnly {
		args["register_only"] = true
	}
	if existing {
		args["existing_only"] = true
	}
	f, problem := p.call(ctx, openTool, opts.Open, args)
	var last Frame
	var keys string
	for problem == "" {
		if f.UnconsumedKeys != "" {
			p.result.Unconsumed = utf8.RuneCountInString(strings.ReplaceAll(f.UnconsumedKeys, "\r\n", "\n"))
			return Unexpected
		}
		if f.Done {
			if f.Reason == "world_busy" {
				return Busy
			}
			if p.result.Steps > 0 && (f.Reason == "quit" || opts.Completed != nil && opts.Completed(f)) {
				return Completed
			}
			return GameEnded
		}
		if ctx.Err() != nil {
			return Cancelled
		}
		if !f.Ready || strings.TrimSpace(f.Prompt) == "" {
			return Unexpected
		}
		if p.result.Steps == 0 {
			p.result.OpenReady = true
		} else {
			p.result.InputReady = true
		}
		d := opts.Decide(ctx, f)
		if d.Turns != nil && *d.Turns >= 0 {
			n := *d.Turns
			p.result.Turns = &n
		}
		if ctx.Err() != nil {
			return Cancelled
		}
		if d.Stop && d.Keys == "" {
			return Completed
		}
		if d.Stop || !(validKeys(d.Keys) || opts.RegisterOnly && d.Op.Action&policy.Register != 0 && registrationLine.MatchString(d.Keys)) {
			return Unexpected
		}
		if p.result.Steps >= opts.MaxSteps {
			return "step limit"
		}
		// Do not hammer a prompt after the game has refused the same choice.
		last.Step = f.Step
		if keys == d.Keys && reflect.DeepEqual(last, f) {
			return Refused
		}
		last, keys = f, d.Keys
		args := map[string]any{"session": p.session, "step": f.Step + 1, "expect_prompt": f.Prompt, "keys": keys}
		p.result.InputAttempted = true
		f, problem = p.call(ctx, inputTool, d.Op, args)
		if problem == "" {
			p.result.Steps++
		}
	}
	return problem
}

var registrationLine = regexp.MustCompile(`^[ -~]{1,30}\n$`)

var quantity = regexp.MustCompile(`^[0-9]{1,10}(\r\n?|\n)$`)

func validKeys(s string) bool {
	if s == "" || len(s) > 12 || !utf8.ValidString(s) {
		return false
	}
	r, n := utf8.DecodeRuneInString(s)
	if n != len(s) {
		return quantity.MatchString(s)
	}
	return unicode.IsPrint(r) || strings.ContainsRune("\r\n\x1b\b\x7f", r)
}
