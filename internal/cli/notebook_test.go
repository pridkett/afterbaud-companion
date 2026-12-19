package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afterbaud-companion/internal/profile"
)

func TestNotebookOffline(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: []string{"pit"}}
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	args := []string{"-game", "pit", "-character", "Pine"}
	if err := run(t.Context(), append([]string{"notebook", "prepare"}, args...)); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"notebook", "prepare", "-game", "other", "-character", "Pine"}); err == nil {
		t.Fatal("accepted disabled game")
	}
	if err := manageNotebook(t.Context(), append([]string{"dial", "-dial", "risk", "-value", "9", "-reason", "new goal"}, args...), nil); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "PIT.md")
	if err := manageNotebook(t.Context(), append([]string{"export", "-out", file}, args...), nil); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(body), "| Risk | 9 |") || !strings.Contains(string(body), "new goal") {
		t.Fatal("missing dial change", err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	if err := manageNotebook(t.Context(), append([]string{"import"}, args...), strings.NewReader(string(body))); err != nil {
		t.Fatal(err)
	}
}

func TestPersonaCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: []string{"bre-native"}}
	if err := profile.Create("home", p); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	ctx := context.WithValue(t.Context(), displayKey{}, display{Writer: &buf})
	runPersona := func(input string, args ...string) error {
		buf.Reset()
		return manageNotebook(ctx, append([]string{"persona", "--character", "Example"}, args...), strings.NewReader(input))
	}
	if err := runPersona("wants='Feed the valleys'\npriority='growth'\n[dials]\nrisk=4", "--from", "-"); err != nil {
		t.Fatal(err)
	}
	saved := buf.String()
	if !strings.Contains(saved, "Feed the valleys") || !strings.Contains(saved, "risk = 4") || !strings.Contains(saved, "grain council") {
		t.Fatal(saved)
	}
	file := filepath.Join(t.TempDir(), "example.toml")
	if err := runPersona("", "--out", file); err != nil {
		t.Fatal(err)
	}
	if stat, err := os.Stat(file); err != nil || stat.Mode().Perm() != 0600 || buf.Len() != 0 {
		t.Fatal("private export", err)
	}
	if err := runPersona("", "--out", file); err == nil {
		t.Fatal("replaced export")
	}
	if err := runPersona("dials.risk=9", "--from", "-", "--reason", "Winter is over"); err != nil || !strings.Contains(buf.String(), "risk = 9") {
		t.Fatal(buf.String(), err)
	}
	if err := runPersona("", "--from", file); err != nil || buf.String() != saved {
		t.Fatal("restore failed", err)
	}
}
