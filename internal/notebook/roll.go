package notebook

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// Prepare returns the existing character, rolling only if no notes exist.
// It must succeed before a separately authorized registration can begin.
func (b *Book) Prepare() (Notes, error) {
	err := b.edit(func(doc string, exists bool) (string, error) {
		if exists {
			return doc, nil
		}
		return roll(b.character), nil
	})
	if err != nil {
		return Notes{}, err
	}
	return b.Read()
}

func pick(pool ...string) string {
	return pool[rand.IntN(len(pool))]
}

func roll(character string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# Game notes\n\n- Character name in game: %s\n\n## Persona\n\n", character)
	fmt.Fprintf(&out, "**Roll:** %s, formerly %s. %s.\n\n",
		pick("ferry pilot", "court musician", "mapmaker", "disgraced magistrate", "duelist"),
		pick("a tax collector", "an acrobat", "a locksmith", "a stowaway", "a baker"),
		pick("Quietly optimistic", "Melodramatic", "Suspicious", "Always cheerful", "Fiercely competitive"))
	fmt.Fprintf(&out, "**Voice:** %s\n\n**Wants:** %s\n\n**Quirk in play:** %s\n\n",
		pick("Speaks in riddles", "Keeps a ship's log", "Drawls like a gambler", "Quotes an old mentor"),
		pick("Erase an old debt", "Protect newcomers", "Retire wealthy", "Prove a prophecy wrong"),
		pick("Names every weapon", "Always keeps a reserve", "Distrusts the first offer", "Repays kindness twice"))
	values := make([]int, len(dialNames))
	for i, name := range dialNames {
		values[i] = 1 + rand.IntN(10)
		fmt.Fprintf(&out, "- %s: %d\n", name, values[i])
	}
	out.WriteString("\n| Dial | Value (1-10) |\n|---|---|\n")
	for i, name := range dialNames {
		fmt.Fprintf(&out, "| %s | %d |\n", name, values[i])
	}
	out.WriteString("\n### Persona changes\n\n## Current state\n\n## Next session\n\n## How the game works\n\n### Confirmed\n\n### Hunches\n\n## Mistakes not to repeat\n\n## Issues to report\n\n## Session log\n")
	return out.String()
}
