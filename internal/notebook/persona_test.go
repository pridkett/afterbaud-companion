package notebook

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPersonaRoundTrip(t *testing.T) {
	sandbox(t)
	b := openBook(t, "north", "one", "pit", "Fir")
	first, err := b.Prepare()
	if err != nil || first.Voice == "" || first.Strategy == "" || !strings.Contains(first.Background, "training yard") {
		t.Fatal(first, err)
	}
	if err := b.Record(Update{State: "Keep this private", Issue: "Check the ferry"}); err != nil {
		t.Fatal(err)
	}
	if err := b.ApplyProfile(strings.NewReader(`background = "The last customs officer."
strategy = "Build farms before filling the treasury."
priority = "growth"
habit = "reserve"
[dials]
risk = 9
loyalty = 10`), "A hard winter"); err != nil {
		t.Fatal(err)
	}
	active := read(t, b)
	if active.Dials["risk"] != 9 || active.Dials["loyalty"] != 10 || active.Dials["greed"] != first.Dials["greed"] || active.Voice != first.Voice || active.Priority != "growth" || active.Habit != "reserve" || !strings.Contains(active.Persona, first.Background) || !strings.Contains(active.Persona, today()) || !strings.Contains(active.Persona, "A hard winter") {
		t.Fatal(active)
	}
	if err := b.SetDial("risk", 4, "save more"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	active = read(t, b)
	if err := active.WriteProfile(&out); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"Fir", "private", "ferry", "A hard winter", "save more"} {
		if strings.Contains(out.String(), private) {
			t.Fatal("unexpected exported field", private)
		}
	}
	if err := b.ApplyProfile(strings.NewReader(out.String()), "duplicate"); err != nil || !reflect.DeepEqual(active, read(t, b)) {
		t.Fatal("reapplying changed profile", err)
	}
	other := openBook(t, "north", "one", "arena", "Traveller")
	if err := other.ApplyProfile(&out, ""); err != nil {
		t.Fatal(err)
	}
	clone := read(t, other)
	if !reflect.DeepEqual(clone.Character, active.Character) || clone.State != "" || clone.Issues != "" {
		t.Fatal("profile copy leaked state or lost traits", clone)
	}
	if err := other.SetDial("risk", 6, "new plan"); err != nil || read(t, b).Dials["risk"] != 4 {
		t.Fatal("linked characters", err)
	}
}

func TestLegacyPersona(t *testing.T) {
	sandbox(t)
	b := openBook(t, "north", "one", "pit", "Fir")
	source := strings.Replace(legacy, "- Risk: 8", `- Risk: 8
- Style: Avoid a fair fight
- Lucky number: 17

**Who they are:**
Keeper of the West Gate.
**Won't do:** Sell the gate.`, 1)
	if err := b.Import(strings.NewReader(source)); err != nil {
		t.Fatal(err)
	}
	prev := read(t, b)
	if prev.Background != "Keeper of the West Gate." || prev.Voice != "Rhyme the last line." || prev.LuckyNumber != 17 || prev.Strategy != "Avoid a fair fight" || prev.WontDo != "Sell the gate." {
		t.Fatal(prev)
	}
	if err := b.ApplyProfile(strings.NewReader(`voice="Polite and terse"`), "Retired from the stage"); err != nil {
		t.Fatal(err)
	}
	next := read(t, b)
	if next.Voice != "Polite and terse" || next.Background != prev.Background || next.State != prev.State || next.Issues != prev.Issues || next.Recaps != prev.Recaps || !strings.Contains(next.Persona, "retired lighthouse keeper") {
		t.Fatal(next)
	}
}

func TestRejectPersona(t *testing.T) {
	sandbox(t)
	b := openBook(t, "north", "one", "pit", "Fir")
	for _, data := range []string{"", `risk=3`, `dials.risk=11`, `dials.bluff=8`, `priority="win"`, `habit="delete"`, `lucky_number=0`, `voice="Bearer CANARY"`, `wants="hello\n## Next"`, `voice="` + strings.Repeat("a", 321) + `"`, `character="New"`} {
		if err := b.ApplyProfile(strings.NewReader(data), ""); err == nil {
			t.Fatal("accepted invalid TOML", data)
		}
	}
	if _, err := b.Read(); !os.IsNotExist(err) {
		t.Fatal("bad input published a notebook", err)
	}
}
