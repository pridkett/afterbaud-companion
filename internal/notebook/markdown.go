package notebook

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Notes projects only the sections needed to resume. Keep private notes out
// of reports, tool arguments and logs.
type Notes struct {
	Persona                                                    string
	Dials                                                      map[string]int
	State, Goals, Confirmed, Hunches, Mistakes, Issues, Recaps string
}

// Update accepts short, player-visible observations. State and Goals replace
// their prior text when supplied. Other fields append dated entries.
type Update struct {
	State, Goals, Confirmed, Hunch, Mistake, Issue, Recap string
}

var (
	dialNames     = []string{"Aggression", "Risk", "Greed", "Loyalty", "Chattiness"}
	dialRow       = regexp.MustCompile(`(?mi)^([ \t]*\|[ \t]*(Aggression|Risk|Greed|Loyalty|Chattiness)[ \t]*\|[ \t]*)([0-9]+)([ \t]*\|[ \t]*)$`)
	characterLine = regexp.MustCompile(`(?mi)^- Character name in game:[ \t]*(.*)$`)
	heading       = regexp.MustCompile(`(?m)^#{1,6}[ \t]+.+$`)
	// Reject common secret fields and raw session artifacts even on import.
	unsafeData = regexp.MustCompile(`(?i)\b(bearer\s+|authorization\b|password\b|passwd\b|credentials?\b|[\w-]*token\b|api[_ -]?key\b|session[_ -]?id\b|hidden[_ -]?state\b|private[_ -]?transcript\b|COMPANION_MODEL_KEY\w*)|://[^/\s]+:[^/\s]+@|-----BEGIN .*PRIVATE KEY-----`)
)

func validText(s string) bool {
	return utf8.ValidString(s) && !unsafeData.MatchString(s) && !strings.Contains(s, marker) &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) == -1
}

func validLine(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\n\t") && validText(s)
}

// Locate a template section by title, keeping other sections verbatim.
// Persona includes its nested roll, voice and change history.
func span(doc, title string) (start, end int) {
	start, end = -1, len(doc)
	for _, loc := range heading.FindAllStringIndex(doc, -1) {
		line := doc[loc[0]:loc[1]]
		if start >= 0 {
			if title != "Persona" || !strings.HasPrefix(line, "###") {
				return start, loc[0]
			}
		} else if strings.EqualFold(strings.TrimSpace(strings.TrimLeft(line, "#")), title) {
			start = loc[1]
		}
	}
	return start, end
}

func section(doc, title string) string {
	start, end := span(doc, title)
	if start == -1 {
		return ""
	}
	return strings.TrimSpace(doc[start:end])
}

func put(doc, title, text string) string {
	start, end := span(doc, title)
	if start == -1 {
		return strings.TrimRight(doc, "\n") + "\n\n## " + title + "\n" + text + "\n"
	}
	return doc[:start] + "\n" + text + "\n\n" + doc[end:]
}

func parse(doc, character string) (Notes, error) {
	if !validText(doc) {
		return Notes{}, errors.New("remove credentials, hidden state, transcripts and control characters from notes")
	}
	for _, match := range characterLine.FindAllStringSubmatch(doc, -1) {
		if name := strings.TrimSpace(match[1]); name != "" && name != character {
			return Notes{}, errors.New("game character mismatch")
		}
	}
	persona := section(doc, "Persona")
	dials := make(map[string]int)
	for _, row := range dialRow.FindAllStringSubmatch(persona, -1) {
		name := strings.ToLower(row[2])
		v, err := strconv.Atoi(row[3])
		if err != nil || v < 1 || v > 10 || dials[name] != 0 {
			return Notes{}, errors.New("expected one value from 1 to 10 for each dial")
		}
		dials[name] = v
	}
	if len(dials) != len(dialNames) {
		return Notes{}, errors.New("expected a Persona section with all five dial rows")
	}
	return Notes{
		Persona: persona, Dials: dials,
		State: section(doc, "Current state"), Goals: section(doc, "Next session"),
		Confirmed: section(doc, "Confirmed"), Hunches: section(doc, "Hunches"),
		Mistakes: section(doc, "Mistakes not to repeat"), Issues: section(doc, "Issues to report"),
		Recaps: section(doc, "Session log"),
	}, nil
}

func today() string { return time.Now().UTC().Format(time.DateOnly) }

// SetDial updates only the active table. The original roll remains intact.
func (b *Book) SetDial(name string, value int, reason string) error {
	if value < 1 || value > 10 || !validLine(reason) {
		return errors.New("provide a dial from 1 to 10 and one line explaining the change")
	}
	return b.edit(func(doc string, _ bool) (string, error) {
		start, end := span(doc, "Persona")
		if start == -1 {
			return "", errors.New("prepare or import a persona first")
		}
		for _, row := range dialRow.FindAllStringSubmatchIndex(doc[start:end], -1) {
			dial := doc[start+row[4] : start+row[5]]
			if !strings.EqualFold(dial, name) {
				continue
			}
			left, right := start+row[6], start+row[7]
			change := fmt.Sprintf("- %s %s %s -> %d — %s", today(), dial, doc[left:right], value, reason)
			doc = doc[:left] + strconv.Itoa(value) + doc[right:]
			return appendEntry(doc, "Persona changes", change), nil
		}
		return "", errors.New("unknown dial")
	})
}

func appendEntry(doc, title, entry string) string {
	old := section(doc, title)
	if old != "" && old != "(none)" {
		entry = old + "\n" + entry
	}
	return put(doc, title, entry)
}

// Record checkpoints each action, including the first costly discovery.
// Keep open issues independent of the newest ten single-line recaps.
func (b *Book) Record(u Update) error {
	return b.edit(func(doc string, exists bool) (string, error) {
		if !exists {
			return "", errors.New("prepare or import a persona first")
		}
		date := today()
		for _, f := range []struct{ title, text string }{
			{"Current state", u.State}, {"Next session", u.Goals},
			{"Confirmed", u.Confirmed}, {"Hunches", u.Hunch},
			{"Mistakes not to repeat", u.Mistake}, {"Issues to report", u.Issue},
			{"Session log", u.Recap},
		} {
			if f.text == "" {
				continue
			}
			if !validLine(f.text) {
				return "", errors.New("use one line of player-visible notes per field")
			}
			entry := "- " + date + " " + f.text
			switch f.title {
			case "Current state", "Next session":
				doc = put(doc, f.title, entry)
			case "Session log":
				doc = put(doc, f.title, compact(entry, section(doc, f.title)))
			default:
				doc = appendEntry(doc, f.title, entry)
			}
		}
		return doc, nil
	})
}

var (
	datedRecap  = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2}) `)
	olderRecaps = regexp.MustCompile(`^_Earlier sessions through (\d{4}-\d{2}-\d{2}) — ([0-9]+)_$`)
	unresolved  = regexp.MustCompile(`(?i)\[ \]|\b(unresolved|pending|open issue|to report|todo)\b`)
)

// Only fold known single-line recaps. Leave multiline legacy entries,
// outstanding tasks and the separate Issues section alone.
func compact(entry, old string) string {
	lines := strings.Split(strings.TrimSpace(entry+"\n"+old), "\n")
	var kept []string
	var through string
	recent, older := 0, 0
	for i, line := range lines {
		if summary := olderRecaps.FindStringSubmatch(line); summary != nil {
			if n, err := strconv.Atoi(summary[2]); err == nil && n > 0 && n <= 1_000_000_000 {
				older += n
				through = max(through, summary[1])
				continue
			}
		}
		single := i+1 == len(lines) || strings.HasPrefix(lines[i+1], "- ") || olderRecaps.MatchString(lines[i+1])
		if date := datedRecap.FindStringSubmatch(line); date != nil && single && !unresolved.MatchString(line) {
			recent++
			if recent > 10 {
				older++
				through = max(through, date[1])
				continue
			}
		}
		kept = append(kept, line)
	}
	if older > 0 {
		kept = append(kept, fmt.Sprintf("_Earlier sessions through %s — %d_", through, older))
	}
	return strings.Join(kept, "\n")
}
