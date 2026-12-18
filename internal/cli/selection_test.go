package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afterbaud-companion/internal/profile"
)

func TestPlayerSelection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := t.Context()
	create := func(name string, games ...string) {
		t.Helper()
		p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: games}
		if err := profile.Create(name, p); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string, args ...string) {
		t.Helper()
		err := dispatch(ctx, args, display{Writer: io.Discard, width: 80})
		if (want == "" && err != nil) || (want != "" && (err == nil || !strings.Contains(err.Error(), want))) {
			t.Errorf("%q: got %v, want %q", args, err, want)
		}
	}

	check("companion init", "play", "--headless")
	create("home", "bre-native")
	check("", "notebook", "prepare", "--headless", "--character", "Example")
	check("", "journal", "--character", "Example")
	check("--profile needs a value", "play", "--profile=")
	check("--game needs a value", "play", "--game=")
	check("enabled installation", "play", "--game", "bre")
	path := filepath.Join(t.TempDir(), "night.json")
	if err := os.WriteFile(path, []byte(`[["--character","Example","--deterministic","--file"]]`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"night", "preview", "--headless", "--plan", path}
	if got := render(t, args, false, 80); !strings.Contains(got, "bre-native") || !strings.Contains(got, "file report true") {
		t.Fatal(got)
	}

	create("default", "thepit", "lord")
	for _, cmd := range []string{"status", "scan", "dashboard", "run", "play", "listen", "skill", "init"} {
		check("--profile", cmd, "--headless")
	}
	check("--profile", "journal", "--game", "thepit", "--character", "Fir")
	check("--game", "play", "--profile", "default", "--headless", "--character", "Fir")
	check("--game", append(args, "--profile", "default")...)
	check("", "notebook", "prepare", "--profile", "default", "--game", "lord", "--character", "Fir")
	check("", "journal", "--profile", "home", "--character", "Example")
}
