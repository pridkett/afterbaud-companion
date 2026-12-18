// Package report turns private playtest observations into Afterbaud checkouts.
// No notebook text, persona, transcript or model output is needed.
package report

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	DailyLimit    = 32
	FeedbackLimit = 16 * 1024
)

// Checkout is the complete afterbaud_report_game argument.
type Checkout struct {
	Game     string `json:"game"`
	Status   string `json:"status"`
	Summary  string `json:"summary"`
	Turns    *int   `json:"turns_remaining,omitempty"`
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Feedback string `json:"feedback,omitempty"`
}

var installation = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,63}$")

func forbidden(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

// Validate checks the board wire contract. It does not confer permission
// to send arbitrary text. Use Visit.Build for the public projection.
func (c Checkout) Validate() error {
	if !installation.MatchString(c.Game) {
		return errors.New("invalid installation ID")
	}
	if c.Status != "finished" && c.Status != "paused" && c.Status != "blocked" {
		return errors.New("status must be finished, paused or blocked")
	}
	if c.Turns != nil && (*c.Turns < 0 || *c.Turns > 999999999) {
		return errors.New("turns_remaining must be 0 to 999999999 or omitted")
	}
	if c.Summary == "" {
		return errors.New("summary is required")
	}
	for _, f := range []struct {
		name, text string
		limit      int
	}{
		{"summary", c.Summary, 240},
		{"harness", c.Harness, 80},
		{"model", c.Model, 100},
	} {
		if len(f.text) > f.limit || !utf8.ValidString(f.text) || strings.TrimSpace(f.text) != f.text || strings.ContainsFunc(f.text, forbidden) {
			return fmt.Errorf("%s must be one trimmed line of plain text up to %d UTF-8 bytes", f.name, f.limit)
		}
	}
	if c.Feedback == "" {
		return nil
	}
	if len(c.Feedback) > FeedbackLimit || !utf8.ValidString(c.Feedback) || strings.TrimSpace(c.Feedback) == "" {
		return errors.New("feedback must be nonblank UTF-8 up to 16384 bytes or omitted")
	}
	for _, r := range strings.ReplaceAll(c.Feedback, "\r\n", "\n") {
		if r != '\n' && r != '\t' && forbidden(r) {
			return errors.New("feedback contains unsupported characters")
		}
	}
	return nil
}
