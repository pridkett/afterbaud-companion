package notebook

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"afterbaud-companion/internal/profile"
)

const legacy = `# Synthetic Arena

- BBS alias: Comet
- Character name in game: Fir

## Persona

**Roll:** retired lighthouse keeper
- Risk: 8

**Voice:** Rhyme the last line.

| Dial | Value (1-10) |
|---|---|
| Aggression | 2 |
| Risk | 8 |
| Greed | 3 |
| Loyalty | 10 |
| Chattiness | 5 |

### Persona changes

## Current state
Just arrived

## Next session
Take the ferry

## How the game works
### Confirmed
Ferry costs 3 coins
### Hunches
Discounts on Fridays

## Map and places
North quay

## Mistakes not to repeat
Missed the ferry at dusk

## Issues to report
Unresolved fare error

## Session log
- 2026-12-02 Pending refund
- 2026-12-01 First visit
`

func sandbox(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func openBook(t *testing.T, board, account, installation, character string) *Book {
	t.Helper()
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: board, AccountID: account, KeyRef: "env:TEST_KEY", Games: []string{"pit", "arena"}}
	b, err := Open(p, installation, character)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fixture(t *testing.T) *Book {
	t.Helper()
	b := openBook(t, "north", "one", "pit", "Fir")
	if err := b.Import(strings.NewReader(legacy)); err != nil {
		t.Fatal(err)
	}
	return b
}

func read(t *testing.T, b *Book) Notes {
	t.Helper()
	n, err := b.Read()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestIsolationAndRoundTrip(t *testing.T) {
	sandbox(t)
	a := fixture(t)
	before := read(t, a)
	if before.State != "Just arrived" || before.Goals != "Take the ferry" || before.Confirmed != "Ferry costs 3 coins" || before.Hunches != "Discounts on Fridays" || before.Mistakes != "Missed the ferry at dusk" || before.Issues != "Unresolved fare error" {
		t.Fatal(before)
	}
	path := filepath.Join(t.TempDir(), "ARENA.md")
	if err := a.Export(path); err != nil {
		t.Fatal(err)
	}
	if err := a.Export(path); !errors.Is(err, os.ErrExist) {
		t.Fatal("export replaced existing file")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != a.binding+legacy {
		t.Fatal("lost original template", err)
	}
	for file, mode := range map[string]os.FileMode{path: 0600, a.dir: 0700, filepath.Join(a.dir, "game.md"): 0600} {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != mode {
			t.Fatal("unsafe mode", file)
		}
	}
	for _, other := range []*Book{
		openBook(t, "north", "two", "pit", "Fir"),
		openBook(t, "south", "one", "pit", "Fir"),
		openBook(t, "south", "two", "pit", "Fir"),
		openBook(t, "north", "one", "arena", "Fir"),
		openBook(t, "north", "one", "pit", "Oak"),
	} {
		if _, err := other.Read(); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("cross-profile read")
		}
		if err := other.Import(strings.NewReader(string(raw))); err == nil {
			t.Fatal("cross-profile restore")
		}
		if other.character == "Fir" {
			notes := strings.Replace(legacy, "Just arrived", "Already left", 1)
			if err := other.Import(strings.NewReader(notes)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !reflect.DeepEqual(read(t, a), before) {
		t.Fatal("another player's edit leaked")
	}
	sandbox(t)
	restored := openBook(t, "north", "one", "pit", "Fir")
	if err := restored.Import(strings.NewReader(string(raw))); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read(t, restored), before) {
		t.Fatal("lost imported persona")
	}
}

func TestFirstRollAndDials(t *testing.T) {
	sandbox(t)
	b := openBook(t, "north", "one", "pit", "Fir")
	first, err := b.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.Persona, "**Roll:**") || len(first.Dials) != 5 {
		t.Fatal(first)
	}
	if err := b.Import(strings.NewReader(legacy)); err == nil {
		t.Fatal("replaced first roll")
	}
	t.Setenv("COMPANION_MODEL", "another-model")
	reopened := openBook(t, "north", "one", "pit", "Fir")
	second, err := reopened.Prepare()
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("rerolled", err)
	}
	for i, dial := range dialNames {
		if err := reopened.SetDial(dial, 1+i, "a new plan"); err != nil {
			t.Fatal(err)
		}
	}
	after := read(t, b)
	for i, dial := range dialNames {
		name := strings.ToLower(dial)
		log := fmt.Sprintf("%s %d -> %d", dial, first.Dials[name], 1+i)
		if after.Dials[name] != 1+i || !strings.Contains(after.Persona, log) || !strings.Contains(after.Persona, fmt.Sprintf("- %s: %d", dial, first.Dials[name])) {
			t.Fatal(after)
		}
	}
	for _, v := range []int{0, 11} {
		if err := b.SetDial("risk", v, "test"); err == nil {
			t.Fatal("accepted dial out of range")
		}
	}
}

func TestInterruptedWriteAndResume(t *testing.T) {
	if os.Getenv("NOTEBOOK_TEST_EXIT") == "1" {
		b := openBook(t, "north", "one", "pit", "Fir")
		if _, err := b.Read(); err != nil {
			t.Fatal(err)
		}
		err := publish(filepath.Join(b.dir, "game.md"), true, func(w io.Writer) error {
			if _, err := io.WriteString(w, "partial"); err != nil {
				return err
			}
			// Simulate process loss. Deferred cleanup must not run.
			os.Exit(42)
			return nil
		})
		t.Fatal("write completed", err)
	}
	sandbox(t)
	b := fixture(t)
	if err := b.Record(Update{State: "20 coins", Confirmed: "Revealed island", Issue: "Boarding failed", Hunch: "May need a pass", Mistake: "Bought twice", Goals: "Ask about passes"}); err != nil {
		t.Fatal(err)
	}
	before := read(t, b)
	child := exec.Command(os.Args[0], "-test.run=^TestInterruptedWriteAndResume$")
	child.Env = append(os.Environ(), "NOTEBOOK_TEST_EXIT=1")
	var exit *exec.ExitError
	if out, err := child.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("expected process loss during write, got %v %s", err, out)
	}
	t.Setenv("COMPANION_MODEL", "another-model")
	reopened := openBook(t, "north", "one", "pit", "Fir")
	if !reflect.DeepEqual(before, read(t, reopened)) || !strings.Contains(before.Confirmed, "Revealed island") {
		t.Fatal("lost costly discovery")
	}
	for i := 1; i <= 15; i++ {
		if err := reopened.Record(Update{State: fmt.Sprintf("step %d", i), Recap: fmt.Sprintf("visit %02d", i)}); err != nil {
			t.Fatal(err)
		}
		if got := read(t, b).State; !strings.HasSuffix(got, fmt.Sprintf("step %d", i)) {
			t.Fatal("stale checkpoint", got)
		}
	}
	n := read(t, b)
	if strings.Count(n.Recaps, "visit ") != 10 || strings.Contains(n.Recaps, "visit 05") ||
		!strings.Contains(n.Recaps, "— 6_") || !strings.Contains(n.Recaps, "Pending refund") ||
		!strings.Contains(n.Issues, "Unresolved fare error") || !strings.Contains(n.Issues, "Boarding failed") {
		t.Fatal(n)
	}
}

func TestRejectUnsafeNotesAndLinks(t *testing.T) {
	sandbox(t)
	b := openBook(t, "north", "one", "pit", "Fir")
	for _, bad := range []string{"Bearer CANARY", "password=CANARY", "session_id: CANARY", "hidden_state: CANARY", "token: CANARY", "\x1b[0mCANARY"} {
		if err := b.Import(strings.NewReader(legacy + bad)); err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Fatal("accepted or echoed secret")
		}
	}
	if err := b.Import(strings.NewReader(strings.Replace(legacy, "Fir", "Oak", 1))); err == nil {
		t.Fatal("accepted another character")
	}
	b = fixture(t)
	before := read(t, b)
	if err := b.Record(Update{Issue: "api_key=CANARY"}); err == nil {
		t.Fatal("accepted secret")
	}
	if err := b.Record(Update{Recap: "reached town\n## Persona"}); err == nil {
		t.Fatal("accepted heading injection")
	}
	if !reflect.DeepEqual(before, read(t, b)) {
		t.Fatal("failed update changed notebook")
	}
	other := openBook(t, "north", "two", "pit", "Fir")
	if err := os.Symlink(filepath.Join(b.dir, "game.md"), filepath.Join(other.dir, "game.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Prepare(); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestConcurrentEdits(t *testing.T) {
	sandbox(t)
	b := fixture(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := b.Record(Update{Issue: fmt.Sprintf("incident %d", i)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := read(t, b).Issues; strings.Count(got, "incident") != 8 {
		t.Fatal(got)
	}
}
