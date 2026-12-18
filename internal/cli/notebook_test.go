package cli

import (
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
