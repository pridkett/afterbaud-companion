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
		return roll(b.character, b.installation)
	})
	if err != nil {
		return Notes{}, err
	}
	return b.Read()
}

func pick(pool ...string) string {
	return pool[rand.IntN(len(pool))]
}

// Tie the first roll to the world without treating an installation ID as
// prose or inventing events in the player's actual save.
func setting(game string) string {
	switch game {
	case "bre-native":
		return "the grain council of a frontier realm"
	case "sre":
		return "the imperial treasury on a distant moon"
	case "lord", "lord-native":
		return "the back room of the Red Dragon Inn"
	case "usurper", "usurper-go":
		return "a guild above the dungeon gates"
	case "thepit", "thepit-go", "pit":
		return "the training yard behind the arena"
	case "tradewars-go":
		return "a freighter on the outer trade routes"
	case "the-realms":
		return "a border court with a disputed map"
	case "kitty-planets":
		return "a colony at the edge of the fleet's charts"
	case "exultimate":
		return "a small harbour in Britannia"
	default:
		return "a remote frontier outpost"
	}
}

func newCharacter(game string) Character {
	past := pick("ferry pilot", "court musician", "mapmaker", "magistrate in exile", "duelist", "lighthouse keeper", "retired spy", "street magician")
	first := pick("a tax collector", "an acrobat", "a locksmith", "a stowaway", "a baker", "a beekeeper", "a typesetter")
	c := Character{
		Background:  fmt.Sprintf("Once %s, later a %s. Found a second home at %s.", first, past, setting(game)),
		Temperament: pick("Quietly optimistic", "Melodramatic", "Suspicious but courteous", "Cheerful under pressure", "Fiercely competitive", "Dry and methodical"),
		Voice:       pick("Keeps a log. ‘Day six. Still afloat. That counts.’", "Quotes an old mentor. ‘Measure twice, draw steel once.’", "Speaks in wagers. ‘A silver piece says we get there first.’", "Uses legal language. ‘I move that we live to see tomorrow.’", "Speaks in omens. ‘Three crows. A good day to leave.’"),
		Grudge:      pick("A former partner sold the same map twice.", "The guild erased a sibling's name from its records.", "A patron called the last rescue a lucky accident.", "An old employer still owes six months of wages."),
		Priority:    pick("security", "growth", "wealth", "discovery", "balanced"),
		Habit:       pick("reserve", "opportunist", "lucky"),
		LuckyNumber: 2 + rand.IntN(98),
		Dials:       make(map[string]int),
	}
	switch c.Priority {
	case "security":
		c.Strategy = "Bank a windfall and keep a way out of every fight."
		c.Wants = "Keep a refuge solvent through the worst winter on record."
		c.WontDo = "Risk the last provisions for a moment of glory."
	case "growth":
		c.Strategy = "Reinvest early profits in production, then defend the gains."
		c.Wants = "Build a settlement big enough to bring the old crew home."
		c.WontDo = "Sell the means of making a living for a quick gain."
	case "wealth":
		c.Strategy = "Make every purchase earn its keep. Count the cost of a defeat before fighting."
		c.Wants = "Buy back the family business and cancel its debts."
		c.WontDo = "Spend money just to impress a rival."
	case "discovery":
		c.Strategy = "Explore unfamiliar routes first and leave enough supplies to get home."
		c.Wants = "Put a name to every blank spot on a half-finished map."
		c.WontDo = "Retrace a route while a safe alternative remains."
	default:
		c.Strategy = "Fix the weakest part of the operation before chasing another victory."
		c.Wants = "Leave a prosperous home for the next generation."
		c.WontDo = "Stake everything on a single plan."
	}
	switch c.Habit {
	case "reserve":
		c.Quirk = "Keeps a second purse sewn into a coat lining."
	case "opportunist":
		c.Quirk = "Counts the opponent's mistakes before pressing an advantage."
	case "lucky":
		c.Quirk = "Counts around the exits until the lucky number comes up."
	}
	for _, name := range dialNames {
		c.Dials[strings.ToLower(name)] = 1 + rand.IntN(10)
	}
	return c
}

func roll(character, game string) (string, error) {
	c := newCharacter(game)
	block, err := c.block()
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Game notes\n\n- Character name in game: %s\n\n## Persona\n\n", character)
	fmt.Fprintf(&out, "**Roll:** %s %s.\n\n", c.Background, c.Temperament)
	fmt.Fprintf(&out, "- Voice: %s\n- Motive: %s\n- Style: %s\n- Grudge: %s\n- Won't do: %s\n- Quirk: %s\n- Priority: %s\n- Habit: %s\n- Lucky number: %d\n", c.Voice, c.Wants, c.Strategy, c.Grudge, c.WontDo, c.Quirk, c.Priority, c.Habit, c.LuckyNumber)
	for _, name := range dialNames {
		fmt.Fprintf(&out, "- %s: %d\n", name, c.Dials[strings.ToLower(name)])
	}
	out.WriteString("\n| Dial | Value (1-10) |\n|---|---|\n")
	for _, name := range dialNames {
		fmt.Fprintf(&out, "| %s | %d |\n", name, c.Dials[strings.ToLower(name)])
	}
	fmt.Fprintf(&out, "\n### %s\n\n%s\n", profileSection, block)
	out.WriteString("\n### Persona changes\n\n## Current state\n\n## Next session\n\n## How the game works\n\n### Confirmed\n\n### Hunches\n\n## Mistakes not to repeat\n\n## Issues to report\n\n## Session log\n")
	return out.String(), nil
}
