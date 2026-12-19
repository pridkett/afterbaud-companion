package transport

import (
	"strings"
	"testing"
)

// Run against the installed worker, board activity and report store.
// The random first encounter can also be a discovery or a fatal fight.
func TestUsurperCLI(t *testing.T) {
	f := newFixture(t, "usurper-go")
	f.setup(t)
	play := func(name string, extra ...string) (string, error) {
		args := []string{"play", "-game", f.game.ID, "-character", name, "-deterministic"}
		data, err := f.companion(t, "", append(args, extra...)...).CombinedOutput()
		return strings.ReplaceAll(string(data), f.token, "[redacted]"), err
	}
	if msg, err := play("Traveller"); err == nil || !strings.Contains(msg, "blocked") || !strings.Contains(msg, "seat closed") {
		t.Fatalf("unguarded first visit: %s", msg)
	}
	msg, err := play("Traveller", "-create", "-file", "-turns", "12")
	t.Log(msg)
	if !strings.Contains(msg, "seat closed") || !strings.Contains(msg, "checkout verified") ||
		!strings.Contains(msg, "HP ") || f.reports.Load() != 1 {
		t.Fatal("missing registration or checkout")
	}
	if err != nil {
		if !strings.Contains(msg, "paused") {
			t.Fatal("unexpected failure", err)
		}
		return
	}
	if strings.Contains(msg, "finished") && strings.Contains(msg, "Defeat on floor 1. HP 0/25") {
		return
	}
	if !strings.Contains(msg, "finished") || !strings.Contains(msg, "24 fights left") {
		t.Fatal("unexpected dungeon result")
	}
	if msg, err := play("Stranger"); err == nil || !strings.Contains(msg, "character name mismatch") || !strings.Contains(msg, "0 steps") {
		t.Fatalf("accepted different character: %s", msg)
	}
	out, _ := f.companion(t, "", "play", "Usurper", "--style", "cautious", "--turns", "12").CombinedOutput()
	daily := strings.ReplaceAll(string(out), f.token, "[redacted]")
	if !strings.Contains(daily, "checkout verified") || !strings.Contains(daily, "HP ") || f.reports.Load() != 2 || f.app.GamePresenceFor(f.game.ID, f.player).Self.Console {
		t.Fatalf("daily dungeon: %s", daily)
	}
}

func TestUsurperTerminal(t *testing.T) {
	f := newFixture(t, "usurper-go")
	f.play(t, "ansi", `
wait Enter town
keys p
wait Character name
type Traveller
keys enter
wait Choose your race
keys 5
wait Choose your profession
keys 3
wait Gender
keys f
wait Customize
keys n
wait Ask companion
type /1
wait Question >
type draft-secret
keys esc
wait Ask companion
type /1
wait Question >
type Where now?
keys enter
wait Try the gate.
keys enter
wait Ask companion
keys q
wait Return to the board
keys b
wait-exit
`, "play", "--dir", f.game.Directory)
}
