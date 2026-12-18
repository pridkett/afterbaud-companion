// Package night serializes a player's scheduled visits and records the last
// board day independently of profile names, credentials and local clocks.
package night

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/outbox"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

type Status struct {
	ID, Day, Pause string
	Jobs           []Job
	// Last local date consumed by watch, independent of board midnight.
	Scheduled string
}

type Job struct {
	Game, State, Visit, Recap, Report string
	Calls                             int
	Turns                             *int
	Attempts                          int
	RetryAt                           time.Time
	// A crash reserves the entire possible planning charge.
	Reserved  int
	DraftHold bool // no ship ID in the shared projection
	Resume    bool // distinguish saved-game objectives in the dashboard
}

func (j Job) waiting() bool { return j.State == "queued" || j.State == "busy" }

func (s Status) PendingGames() []string {
	var games []string
	for _, job := range s.Jobs {
		if job.waiting() {
			games = append(games, job.Game)
		}
	}
	return games
}

type record struct {
	Status
	Binding, Plan string
}

func bindingFor(p profile.Profile) string {
	key, _ := json.Marshal([2]string{p.BoardID, p.AccountID})
	return ledger.Digest(key)
}

const file = "run.v1"

func decode(data []byte, binding string) (record, error) {
	s := record{Binding: binding}
	if data != nil && (json.Unmarshal(data, &s) != nil || s.Binding != binding || (s.Day != "" && (s.ID == "" || len(s.Jobs) == 0))) {
		return record{}, errors.New("invalid Night Shift record")
	}
	return s, nil
}

// Snapshot is for displays only. It never takes the worker's ledger lock.
func Snapshot(p profile.Profile) (Status, error) {
	binding := bindingFor(p)
	data, err := ledger.Snapshot("night", binding, file)
	if err != nil {
		return Status{}, err
	}
	s, err := decode(data, binding)
	return s.Status, err
}

func state(p profile.Profile, change func(*record) error) (Status, error) {
	binding := bindingFor(p)
	var dir *os.File
	var err error
	// Controls share only short local read/modify/write transactions. Never
	// hold this lock during a board request or while waiting for a game.
	for range 40 {
		dir, err = ledger.Open("night", binding)
		if !errors.Is(err, ledger.ErrBusy) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil {
		return Status{}, err
	}
	defer dir.Close()
	data, err := ledger.Read(dir, file)
	if err != nil {
		return Status{}, err
	}
	s, err := decode(data, binding)
	if err != nil {
		return Status{}, err
	}
	if change != nil {
		if err := change(&s); err != nil {
			return s.Status, err
		}
		data, err = json.Marshal(s)
		if err == nil {
			err = ledger.Write(dir, file, data)
		}
	}
	return s.Status, err
}

// Read returns the most recent board day's recap without contacting the board.
func Read(p profile.Profile) (Status, error) { return state(p, nil) }

func Control(p profile.Profile, action, game string) error {
	_, err := state(p, func(s *record) error {
		switch action {
		case "pause":
			if s.Pause == "" {
				s.Pause = "paused by player"
			}
		case "resume":
			for i, j := range s.Jobs {
				if j.State == "running" {
					return errors.New("wait for seat release or restart Night Shift to recover")
				}
				if j.State == "interrupted" {
					// A lost checkout response can leave an approved report behind.
					_, mode, err := report.Load(p, j.Visit)
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
					if mode == report.File {
						j.State = "unconfirmed"
					}
				}
				if j.State == "unconfirmed" {
					receipt, err := outbox.Review(p, j.Visit)
					if err != nil || receipt.Filed != receipt.Total && !receipt.Retained() {
						return errors.New("resolve the unconfirmed checkout in outbox before resuming")
					}
					s.Jobs[i].State = "reviewed"
					s.Jobs[i].Report = "checkout verified"
					if receipt.Retained() {
						s.Jobs[i].Report = "unsent · " + receipt.Reason
					}
				}
			}
			s.Pause = ""
		case "skip":
			for i, j := range s.Jobs {
				if j.Game == game && j.waiting() {
					s.Jobs[i].State = "skipped"
					return nil
				}
			}
			return errors.New("choose a queued or busy game from night status")
		default:
			return errors.New("unknown Night Shift control")
		}
		return nil
	})
	return err
}
