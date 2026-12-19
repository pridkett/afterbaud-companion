package cli

import (
	"context"
	"strings"
	"testing"

	"afterbaud-companion/internal/journal"
	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
)

func TestJournalOffline(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: []string{"pit"}}
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	args := []string{"-game", "pit", "-character", "Pine"}
	if err := run(t.Context(), append([]string{"journal"}, args...)); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := showJournal(t.Context(), []string{"-game", "other", "-character", "Pine"}, &out); err == nil {
		t.Fatal("accepted disabled game")
	}
	j, err := journal.Open(policy.Target{Board: "north", Account: "one", Game: "pit", Character: "Pine"})
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	in := journal.Intent{Tool: "pit_console_input", Args: `{"session":"private-seat","keys":"xyz","step":1}`, Replay: journal.Console}
	if err := j.Dispatch(t.Context(), in, func(context.Context, journal.Intent) (journal.Outcome, error) { return journal.Unknown, nil }); err != journal.ErrPending {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if err := showJournal(t.Context(), args, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Review required") || strings.Contains(out.String(), "private-seat") || strings.Contains(out.String(), "xyz") {
		t.Fatal("missing or unsafe review")
	}
}
