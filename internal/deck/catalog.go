package deck

import (
	"fmt"
	"strings"

	"afterbaud-companion/internal/link"
)

// The board can advertise private questions without a particular terminal
// game offering an invitation. Keep that distinct from game automation.
func AccessLine(a link.Access, width int, heading bool) string {
	rights, advice, solo, share, reports := "-", "-", "-", "-", "-"
	switch {
	case strings.Contains(a.Rights, "write"):
		rights = "Player"
	case strings.Contains(a.Rights, "read"):
		rights = "Read only"
	}
	if strings.Contains(a.Advice, "board") {
		advice = "Board"
	}
	if strings.Contains(a.Advice, "listen") {
		if advice == "Board" {
			advice = "Both"
		} else {
			advice = "Listener"
		}
	}
	if a.Solo != "" && a.Solo != "no" {
		solo = "Yes"
	}
	if a.Sharing != "" && a.Sharing != "no" {
		share = "F3"
	}
	if a.Reporting == "yes" {
		reports = "Yes"
	}
	if heading {
		a.ID, rights, advice, solo, share, reports = "GAME ID", "ACCESS", "HINTS", "SOLO", "SHARE", "REPORT"
	}
	nameWidth := min(36, max(14, width-42))
	return fmt.Sprintf("%-*s  %-9s  %-8s  %-4s  %-5s  %s", nameWidth, clip(a.ID, nameWidth), rights, advice, solo, share, reports)
}

func (d panel) catalogFrame(width, rows int, put func(int, int, string)) {
	entries := d.Home.Catalog
	put(0, mint, fmt.Sprintf("GAME ACCESS   /   %s   /   %d games", d.Home.Profile, len(entries)))
	put(2, lilac, AccessLine(link.Access{}, width-4, true))
	put(3, dim, strings.Repeat("-", width-4))
	size := rows - 9
	pages := max(1, (len(entries)+size-1)/size)
	start := d.page % pages * size
	for i, a := range entries[start:min(start+size, len(entries))] {
		color := white
		if i%2 == 1 {
			color = lilac
		}
		if a.Rights == "" {
			color = peach
		}
		put(4+i, color, AccessLine(a, width-4, false))
	}
	if len(entries) == 0 {
		put(5, peach, "No games found. Check your player key and grants.")
	}
	put(rows-5, dim, strings.Repeat("-", width-4))
	put(rows-4, white, "Board = ask via A on the Door games menu where offered.")
	put(rows-3, white, "In-game shortcuts depend on the game and display mode.")
	put(rows-2, dim, "Solo = automated play. Both = board and listener.")
	footer := "[Enter] Back to dashboard"
	if pages > 1 {
		footer += fmt.Sprintf("   [J] More   %d/%d", d.page%pages+1, pages)
	}
	put(rows-1, mint, footer)
}
