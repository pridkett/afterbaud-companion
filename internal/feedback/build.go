package feedback

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The Markdown is the only index. Scan all dates to reserve IDs even if
// rebuilding an older day, and remember the earliest evidence across gaps.
type reference struct {
	number int
	day    string
	at     time.Time
}

type history struct {
	last  int
	byKey map[string]reference
	byDay map[string][]string
}

var marker = regexp.MustCompile(`^<!-- feedback-item: ([0-9a-f]{64}) ([1-9][0-9]{0,8}) ([0-9-]+) ([^ ]+) -->$`)

func readHistory(root string) (history, error) {
	h := history{byKey: make(map[string]reference), byDay: make(map[string][]string)}
	numbers := make(map[int]string)
	files, err := os.ReadDir(root)
	if err != nil {
		return h, err
	}
	invalid := errors.New("invalid or conflicting feedback history")
	for _, file := range files {
		stamp, err := time.Parse("FEEDBACK_20060102.md", file.Name())
		if err != nil || stamp.Year() < 1 {
			continue
		}
		if !file.Type().IsRegular() {
			return h, invalid
		}
		day := stamp.Format(time.DateOnly)
		raw, err := os.ReadFile(filepath.Join(root, file.Name()))
		if err != nil {
			return h, err
		}
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "<!-- feedback-item:") {
				continue
			}
			m := marker.FindStringSubmatch(line)
			if m == nil {
				return h, invalid
			}
			n, _ := strconv.Atoi(m[2])
			at, err := time.Parse(time.RFC3339Nano, m[4])
			_, dayErr := date(m[3])
			key := m[1]
			old := h.byKey[key]
			if err != nil || at.IsZero() || dayErr != nil || m[3] > day || (numbers[n] != "" && numbers[n] != key) || (old.number != 0 && old.number != n) {
				return h, invalid
			}
			numbers[n] = key
			h.last = max(h.last, n)
			h.byDay[day] = append(h.byDay[day], key)
			if old.number == 0 || m[3] < old.day || (m[3] == old.day && at.Before(old.at)) {
				h.byKey[key] = reference{n, m[3], at}
			}
		}
		if err := scanner.Err(); err != nil {
			return h, err
		}
	}
	return h, nil
}

func (h *history) remember(day string, i *issue) reference {
	ref := h.byKey[i.key]
	if ref.number == 0 {
		h.last++
		ref.number = h.last
	}
	if ref.day == "" || day < ref.day || (day == ref.day && i.first.Before(ref.at)) {
		ref.day, ref.at = day, i.first
	}
	h.byKey[i.key] = ref
	h.byDay[day] = append(h.byDay[day], i.key)
	return ref
}

// Preserve previously issued numbers even when a refresh omits a problem.
// Reservations are invisible and do not count as new reports.
func (h history) markers(out *strings.Builder, day string) {
	keys := h.byDay[day]
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		ref := h.byKey[key]
		fmt.Fprintf(out, "<!-- feedback-item: %s %d %s %s -->\n", key, ref.number, ref.day, ref.at.UTC().Format(time.RFC3339Nano))
	}
}

// Build reads only local private state. Never advance the first coverage
// date past a failed pull, as pending_days starts at the earliest file.
func Build(root string) ([]string, error) {
	b, err := Load(root)
	if err != nil {
		return nil, err
	}
	h, err := readHistory(root)
	if err != nil {
		return nil, err
	}
	if b.FirstRun {
		for len(b.Days) > 0 && len(b.Days[0].Games) == 0 {
			b.Days = b.Days[1:]
		}
	}
	for _, failed := range b.Failed {
		if _, err := date(failed); err != nil || slices.ContainsFunc(b.Days, func(d Day) bool { return d.Day == failed }) {
			return nil, errors.New("inconsistent failed dates")
		}
		if b.FirstRun && (len(b.Days) == 0 || failed < b.Days[0].Day) {
			return nil, errors.New("retry the first fetch before building to keep earlier failures pending")
		}
	}
	var written []string
	for _, d := range b.Days {
		stamp, _ := date(d.Day)
		name := stamp.Format("FEEDBACK_20060102.md")
		body := render(b, d, &h)
		if err := writeVerified(root, name, body); err != nil {
			return written, err
		}
		written = append(written, name)
	}
	if len(b.Failed) > 0 {
		return written, errors.New("failed dates remain pending. Retry feedback fetch")
	}
	return written, nil
}

func writeVerified(root, name, body string) error {
	f, err := os.CreateTemp(root, ".feedback-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(body)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return err
	}
	if string(data) != body {
		return errors.New("feedback verification failed")
	}
	return os.Rename(f.Name(), filepath.Join(root, name))
}
