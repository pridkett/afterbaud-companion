package cli

import (
	"slices"
	"testing"

	"afterbaud-companion/internal/profile"
)

func TestPlaytestTargets(t *testing.T) {
	games := []string{"thepit-go", "bre-native", "lord-native", "sre"}
	for name, want := range map[string]string{"BRE": "bre-native", "sre": "sre", "Lord": "lord-native", "thepit-go": "thepit-go"} {
		ids, err := dailyGames(games, name, false)
		if err != nil || !slices.Equal(ids, []string{want}) {
			t.Fatal(ids, err)
		}
	}
	if _, err := dailyGames([]string{"bre"}, "BRE", false); err == nil {
		t.Fatal("routed to DOS door")
	}
	ids, err := dailyGames(games, "", true)
	if err != nil || !slices.Equal(ids, games) {
		t.Fatal(ids, err)
	}
}

func TestDailyConflicts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := profile.Create("home", profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "one", AccountID: "two", KeyRef: "env:UNSET", Games: []string{"bre-native"}}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"BRE", "--all"}, {"--all", "--character", "One"}, {"BRE", "--create"}, {"BRE", "--game", "bre-native"}, {"--all", "--style", "unknown"}, {"--all", "--turns", "0"}} {
		if err := run(t.Context(), append([]string{"play"}, args...)); err == nil {
			t.Fatal("accepted", args)
		}
	}
}
