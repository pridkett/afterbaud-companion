package notebook

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

// Character is the portable, editable part of a persona. Identity, the first
// roll, change history and game state are deliberately outside this type.
type Character struct {
	Background  string         `toml:"background"`
	Temperament string         `toml:"temperament"`
	Voice       string         `toml:"voice"`
	Wants       string         `toml:"wants"`
	Strategy    string         `toml:"strategy"`
	Grudge      string         `toml:"grudge"`
	WontDo      string         `toml:"wont_do"`
	Quirk       string         `toml:"quirk"`
	Priority    string         `toml:"priority"`
	Habit       string         `toml:"habit"`
	LuckyNumber int            `toml:"lucky_number"`
	Dials       map[string]int `toml:"dials,omitempty"`
}

// Story is the only prose eligible for explicit sharing with a planner.
// Keep history, notes and ambiguous text outside this allowlist.
func (c Character) Story() map[string]string {
	return map[string]string{
		"background": c.Background, "temperament": c.Temperament,
		"voice": c.Voice, "wants": c.Wants, "strategy": c.Strategy,
		"grudge": c.Grudge, "wont_do": c.WontDo, "quirk": c.Quirk,
	}
}

func (c Character) validate() error {
	for _, v := range c.Story() {
		if v != "" && (!validLine(v) || len(v) > 320 || strings.Contains(v, "```")) {
			return errors.New("use one line of up to 320 bytes per character field, without secrets or code fences")
		}
	}
	if !slices.Contains([]string{"balanced", "security", "growth", "wealth", "discovery"}, c.Priority) {
		return errors.New("choose priority balanced, security, growth, wealth or discovery")
	}
	if !slices.Contains([]string{"none", "reserve", "opportunist", "lucky"}, c.Habit) {
		return errors.New("choose habit none, reserve, opportunist or lucky")
	}
	if c.LuckyNumber < 2 || c.LuckyNumber > 99 {
		return errors.New("choose a lucky_number from 2 to 99")
	}
	if len(c.Dials) != len(dialNames) {
		return errors.New("unknown character dial")
	}
	for _, name := range dialNames {
		if v := c.Dials[strings.ToLower(name)]; v < 1 || v > 10 {
			return errors.New("use dial values from 1 to 10")
		}
	}
	return nil
}

const profileSection = "Companion character profile"
const fence = "```toml\n"

// Within the Markdown notebook the existing dial table remains authoritative.
func (c Character) block() (string, error) {
	c.Dials = nil
	raw, err := toml.Marshal(c)
	return fence + string(raw) + "```", err
}

func (c Character) ExportProfile(path string) error {
	return publish(path, false, c.WriteProfile)
}

func (c Character) WriteProfile(w io.Writer) error {
	if _, err := fmt.Fprintln(w, "# priority = balanced, security, growth, wealth or discovery\n# habit = none, reserve, opportunist or lucky"); err != nil {
		return err
	}
	return toml.NewEncoder(w).Encode(c)
}

func characterFrom(persona string, dials map[string]int) (Character, error) {
	c := Character{Priority: "balanced", Habit: "none", LuckyNumber: 7, Dials: dials}
	if start, _ := span(persona, profileSection); start >= 0 {
		block, ok := strings.CutPrefix(section(persona, profileSection), fence)
		data, end := strings.CutSuffix(block, "\n```")
		if !ok || !end {
			return c, errors.New("invalid character profile block")
		}
		// Decode separately to keep even case variants of a dials key
		// from mutating the active table through a shared map.
		c.Dials = nil
		md, err := toml.Decode(data, &c)
		if err != nil || len(md.Undecoded()) > 0 || c.Dials != nil {
			return c, errors.New("invalid character profile in notebook")
		}
		c.Dials = dials
		return c, c.validate()
	}
	// Older Companion notebooks and the original skill use bold labels.
	// Never infer a story from arbitrary sections, notes or change reasons.
	lines := strings.Split(persona, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "#") {
			break
		}
		var field, value string
		switch {
		case strings.HasPrefix(line, "**"):
			field, value, _ = strings.Cut(line[2:], ":**")
			if strings.TrimSpace(value) == "" && i+1 < len(lines) {
				// A short paragraph may start on the next line of the template.
				next := strings.TrimSpace(lines[i+1])
				if next != "" && !strings.ContainsAny(next[:1], "*-#|") {
					value = next
				}
			}
		case strings.HasPrefix(line, "- "):
			field, value, _ = strings.Cut(line[2:], ":")
		default:
			continue
		}
		value = strings.TrimSpace(value)
		if !validLine(value) || len(value) > 320 || strings.Contains(value, "```") {
			continue
		}
		switch strings.ToLower(field) {
		case "roll", "past":
			if c.Background == "" {
				c.Background = value
			}
		case "who they are":
			c.Background = value
		case "voice":
			c.Voice = value
		case "wants", "motive":
			c.Wants = value
		case "won't do":
			c.WontDo = value
		case "grudge":
			c.Grudge = value
		case "temperament":
			c.Temperament = value
		case "strategy", "style":
			c.Strategy = value
		case "quirk in play", "quirk":
			c.Quirk = value
		case "lucky number":
			if n, err := strconv.Atoi(value); err == nil && n >= 2 && n <= 99 {
				c.LuckyNumber = n
			}
		}
	}
	return c, nil
}

// ApplyProfile merges an explicitly supplied TOML fragment under the same
// lock as dial edits. A failed first edit must not create a notebook.
func (b *Book) ApplyProfile(in io.Reader, reason string) error {
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return errors.New("expected a UTF-8 character profile up to 16 KiB")
	}
	if reason != "" && (!validLine(reason) || len(reason) > 320) {
		return errors.New("use one short non-sensitive reason")
	}
	return b.edit(func(doc string, exists bool) (string, error) {
		if !exists {
			var err error
			doc, err = roll(b.character, b.installation)
			if err != nil {
				return "", err
			}
		}
		n, err := parse(doc, b.character)
		if err != nil {
			return "", err
		}
		before := n.Character
		next := before
		next.Dials = maps.Clone(before.Dials)
		md, err := toml.Decode(string(data), &next)
		if err != nil || len(md.Undecoded()) != 0 || len(md.Keys()) == 0 {
			return "", errors.New("invalid character TOML or unknown fields. See help notebook persona")
		}
		if err := next.validate(); err != nil {
			return "", err
		}
		return replaceProfile(doc, before, next, reason)
	})
}

func replaceProfile(doc string, before, next Character, reason string) (string, error) {
	// Apply the active dial table in descending offset order.
	start, end := span(doc, "Persona")
	rows := dialRow.FindAllStringSubmatchIndex(doc[start:end], -1)
	slices.Reverse(rows)
	var changes []string
	for _, row := range rows {
		dial := doc[start+row[4] : start+row[5]]
		key := strings.ToLower(dial)
		if before.Dials[key] != next.Dials[key] {
			changes = append(changes, fmt.Sprintf("%s %d -> %d", dial, before.Dials[key], next.Dials[key]))
			doc = doc[:start+row[6]] + fmt.Sprint(next.Dials[key]) + doc[start+row[7]:]
		}
	}
	oldFields, newFields := before.Story(), next.Story()
	dialChanges := len(changes)
	for _, k := range slices.Sorted(maps.Keys(newFields)) {
		if oldFields[k] != newFields[k] {
			changes = append(changes, k+" changed")
		}
	}
	if before.Priority != next.Priority {
		changes = append(changes, "priority "+before.Priority+" -> "+next.Priority)
	}
	if before.Habit != next.Habit {
		changes = append(changes, "habit "+before.Habit+" -> "+next.Habit)
	}
	if before.LuckyNumber != next.LuckyNumber {
		changes = append(changes, fmt.Sprintf("lucky number %d -> %d", before.LuckyNumber, next.LuckyNumber))
	}
	if len(changes) > dialChanges {
		newBlock, err := next.block()
		if err != nil {
			return "", err
		}
		start, end = span(doc, "Persona")
		body := doc[start:end]
		if i, _ := span(body, profileSection); i < 0 {
			body = strings.TrimRight(body, "\n") + "\n\n### " + profileSection + "\n"
		}
		doc = doc[:start] + put(body, profileSection, newBlock) + doc[end:]
	}
	if len(changes) == 0 {
		return doc, nil
	}
	change := "- " + today() + " " + strings.Join(changes, ", ")
	if reason != "" {
		change += " — " + reason
	}
	return appendEntry(doc, "Persona changes", change), nil
}
