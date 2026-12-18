package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNightPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	write := func(plan string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(plan), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMPANION_CONFIG", filepath.Join(t.TempDir(), "absent"))
	write(`[["-game","thepit","-character","Fir","-turns","10","-deterministic"],["-game","bre-native","-character","Example","-buy-region","-deterministic","-file"]]`)
	args := []string{"night", "preview", "-plan", path}
	got := render(t, args, false, 80)
	for _, part := range []string{"10 turns", "No inference", "5000 gold", "file report true"} {
		if !strings.Contains(got, part) {
			t.Fatal(got)
		}
	}
	write(`[["-game","kitty-planets","-character","Pilot","-hold-ship","42","-deterministic"]]`)
	if got := render(t, args, false, 80); !strings.Contains(got, "hold for ship 42 in an empty draft, without submitting") {
		t.Fatal(got)
	}
	write(`[["-game","kitty-planets","-character","Pilot","-deterministic"]]`)
	if got := render(t, args, false, 80); !strings.Contains(got, "without changing orders") {
		t.Fatal(got)
	}
	for _, invalid := range []string{
		`[["-game","kitty-planets","-character","Pilot","-hold-ship","0","-deterministic"]]`,
		`[["-game","kitty-planets","-character","Pilot","-hold-ship","-1","-deterministic"]]`,
		`[["-game","thepit","-character","Pilot","-hold-ship","1","-deterministic"]]`,
		`[]`, `[["-profile","home","-game","thepit","-character","Fir","-deterministic"]]`, `[["-game","lord","-character","Fir","-deterministic"],["-game","lord","-character","Two","-deterministic"]]`, `[["-game","lord","-character","Fir","-calls","1"]]`, `[["-private-marker"]]`} {
		write(invalid)
		if err := run(t.Context(), args); err == nil || strings.Contains(err.Error(), "private-marker") {
			t.Fatal(invalid, err)
		}
	}
}
