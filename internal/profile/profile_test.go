package profile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReferences(t *testing.T) {
	for _, ref := range []string{"keychain:north-player", "env:PLAYER"} {
		if err := ValidateBoardRef(ref); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"raw-key", "env:bad key", "keychain:-w", "env:COMPANION_MODEL_KEY", "keychain:COMPANION_MODEL_KEY_HOSTED"} {
		if ValidateBoardRef(ref) == nil {
			t.Fatal("accepted invalid or model reference")
		}
	}
	t.Setenv("PLAYER", "secret")
	if key, err := Secret(t.Context(), "env:PLAYER"); err != nil || key != "secret" {
		t.Fatal("credential unavailable")
	}
	t.Setenv("PLAYER", "")
	if _, err := Secret(t.Context(), "env:PLAYER"); err == nil {
		t.Fatal("empty credential")
	}
}

func TestStorage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := Profile{Endpoint: "https://board.example/mcp", KeyRef: "env:PLAYER", BoardID: "board", AccountID: "account", Games: []string{"pit"}}
	if Create("../outside", p) == nil {
		t.Fatal("unsafe profile name")
	}
	if err := Create("test", p); err != nil {
		t.Fatal(err)
	}
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "board-test.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load("test"); err == nil {
		t.Fatal("accepted public file")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(); err == nil {
		t.Fatal("accepted public directory")
	}
}
