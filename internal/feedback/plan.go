package feedback

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var complete = regexp.MustCompile(`^<!-- feedback-meta: .*\bcomplete=true\b.*-->`)

func date(day string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil || d.Year() < 1 {
		return time.Time{}, errors.New("expected a board date YYYY-MM-DD")
	}
	return d, nil
}

// plan mirrors pending_days.py. Inspect only the metadata line, never
// player text or unrelated files. Missing metadata means refresh.
func plan(root, today, named string) (Batch, []string, error) {
	now, err := date(today)
	if err != nil {
		return Batch{}, nil, err
	}
	oldest := now.AddDate(0, 0, -29)
	b := Batch{Today: today}
	if named != "" {
		d, err := date(named)
		if err != nil || d.After(now) {
			return Batch{}, nil, errors.New("choose a valid board date no later than today")
		}
		if d.Before(oldest) {
			b.Unrecoverable = []string{named}
			return b, nil, nil
		}
		return b, []string{named}, nil
	}
	files, err := os.ReadDir(root)
	if err != nil {
		return Batch{}, nil, err
	}
	done := map[string]bool{}
	var start time.Time
	for _, file := range files {
		d, err := time.Parse("FEEDBACK_20060102.md", file.Name())
		if err != nil || d.Year() < 1 {
			continue
		}
		if !file.Type().IsRegular() {
			return Batch{}, nil, errors.New("expected regular feedback files")
		}
		if start.IsZero() || d.Before(start) {
			start = d
		}
		f, err := os.Open(filepath.Join(root, file.Name()))
		if err != nil {
			return Batch{}, nil, err
		}
		scanner := bufio.NewScanner(f)
		if scanner.Scan() {
			line := scanner.Text()
			done[d.Format(time.DateOnly)] = complete.MatchString(line) && !strings.Contains(line, "complete=false")
		}
		f.Close()
		if err := scanner.Err(); err != nil {
			return Batch{}, nil, err
		}
	}
	if start.IsZero() {
		b.FirstRun = true
		start = oldest
	}
	var pull []string
	for d := start; !d.After(now); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		if done[day] {
			continue
		}
		if d.Before(oldest) {
			b.Unrecoverable = append(b.Unrecoverable, day)
		} else {
			pull = append(pull, day)
		}
	}
	return b, pull, nil
}
