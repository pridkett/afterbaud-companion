package cli

import (
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/shift"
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

func TestDailyPlannerDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, key := range []string{"COMPANION_CONFIG", "COMPANION_MODELS", "COMPANION_MODEL", "COMPANION_MODEL_API", "COMPANION_MODEL_URL", "COMPANION_MODEL_KEY"} {
		t.Setenv(key, "")
	}
	plan := func(args ...string) (shift.Options, bool, error) {
		var o shift.Options
		flags := playOptions(&o)
		if err := flags.Parse(args); err != nil {
			t.Fatal(err)
		}
		if err := dailyDefaults(flags, &o); err != nil {
			return o, false, err
		}
		router, err := dailyPlanner(flags, &o)
		return o, router != nil, err
	}
	if o, routed, err := plan(); err != nil || routed || !o.Deterministic {
		t.Fatal("unconfigured player should use local rules", err)
	}
	t.Setenv("COMPANION_MODEL", "ruler")
	if _, _, err := plan(); err == nil {
		t.Fatal("incomplete model configuration went unnoticed")
	}
	if o, routed, err := plan("--deterministic"); err != nil || routed || !o.Deterministic {
		t.Fatal("explicit local play should skip model configuration", err)
	}
	t.Setenv("COMPANION_MODEL_URL", "http://localhost:8081")
	if o, routed, err := plan("--all"); err != nil || !routed || o.Deterministic || o.OmitPersona || o.Calls != math.MaxInt || o.Turns != math.MaxInt || o.Duration != 0 || o.CallMicros != -1 {
		t.Fatal("expected in-character planning through daily exhaustion", err)
	}
	if o, routed, err := plan("--all", "--calls=5", "--turns=600", "--duration=10m"); err != nil || !routed || o.Calls != 5 || o.Turns != 600 || o.Duration != 10*time.Minute {
		t.Fatal("lost explicit daily limits", err)
	}
	if o, routed, err := plan("--share-persona=false", "--call-micros=2", "--spend-micros=8"); err != nil || !routed || !o.OmitPersona || o.CallMicros != 2 || o.SpendMicros != 8 {
		t.Fatal("expected priced planning without the story", err)
	}
	for _, args := range [][]string{{"--calls=0"}, {"--duration=0"}, {"--duration=-1m"}, {"--turns=0"}, {"--call-micros=-1"}, {"--spend-micros=0"}, {"--call-micros=3", "--spend-micros=2"}} {
		if _, _, err := plan(args...); err == nil {
			t.Fatal("accepted invalid budget", args)
		}
	}
	file := t.TempDir() + "/models.json"
	if err := os.WriteFile(file, []byte(`{"profiles":{"local":{"endpoint":"http://localhost:8081","model":"helper","timeout":"20s","context_bytes":8192,"max_tokens":100,"call_budget":10}},"tasks":{"hints":"local"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := plan("--models", file); err == nil || err.Error() != "no profile configured for this model task" {
		t.Fatal("explicit routes must include planning", err)
	}
}
