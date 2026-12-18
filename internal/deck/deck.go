package deck

import (
	"errors"
	"fmt"
	"golang.org/x/term"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	bg    = 234
	dim   = 146
	white = 255
	peach = 222
	rose  = 211
	mint  = 122
	lilac = 147
)

type demo struct{ tab, turn, mode, model int }

var models = []string{"LOCAL / compact", "HOSTED / fast", "HOSTED / deep"}
var games = []string{"Exultimate", "The PIT!", "Trade Wars 2002", "The Realms", "Barren Realms Elite", "Solar Realms Elite", "LORD", "Usurper", "Kitty Planets"}

func (d *demo) key(c byte) bool {
	switch c {
	case 'q', 'Q', 3, 4:
		return false
	case '1', '2', '3':
		d.tab = int(c - '1')
	case '\t':
		d.tab = (d.tab + 1) % 3
	case 'm', 'M':
		d.model = (d.model + 1) % len(models)
	case ' ':
		if d.tab == 0 {
			d.mode = (d.mode + 1) % 4
		} else if d.tab == 1 {
			if d.turn == 4 {
				d.turn = 0
				d.tab = 2
			} else {
				d.turn++
			}
		}
	case 'x', 'X':
		d.mode = 3
		d.tab = 0
	}
	return true
}
func (d demo) render() string {
	var buf strings.Builder
	put := func(row, col, fg, b int, s string) {
		if col+utf8.RuneCountInString(s) > 81 {
			panic("line overflow: " + s)
		}
		fmt.Fprintf(&buf, "\x1b[%d;%dH\x1b[0;38;5;%d;48;5;%dm%s", row, col, fg, b, s)
	}
	bar := func(y, c int) { put(y, 1, white, c, strings.Repeat(" ", 80)) }
	for y := 7; y <= 24; y++ {
		bar(y, bg)
	}
	bar(7, 55)
	put(7, 3, white, 55, "COMPANION  /  ARTEMIS")
	put(7, 31, peach, 55, "*  OFFLINE DEMO")
	put(7, 57, white, 55, models[d.model])
	for i, name := range []string{"Live link", "Night shift", "Reports"} {
		col := 3 + i*20
		fg, b := dim, bg
		if i == d.tab {
			fg, b = bg, mint
		}
		put(9, col, fg, b, fmt.Sprintf(" [%d] %-12s", i+1, name))
	}
	put(9, 66, lilac, bg, "BOARD   22:14")
	put(10, 3, 60, bg, strings.Repeat("─", 76))
	for y := 11; y <= 21; y++ {
		put(y, 28, 60, bg, "│")
	}
	label := func(y int, s string) { put(y, 31, dim, bg, s) }
	line := func(y int, s string) { put(y, 31, white, bg, s) }
	accent := func(y int, s string) { put(y, 31, peach, bg, s) }
	left := func(y int, s string) { put(y, 3, dim, bg, s) }
	heading := func(s string) { put(11, 3, rose, bg, s) }
	action := ""
	switch d.tab {
	case 0:
		heading("01   EXULTIMATE")
		left(13, "PLAYER")
		put(14, 3, white, bg, "Artemis / Trinsic")
		left(16, "CONTROL")
		put(17, 3, mint, bg, []string{"Tips only", "Shared play", "Player has priority", "Disconnected"}[d.mode])
		left(19, "INFERENCE")
		put(20, 3, white, bg, "1 reply   0 images")
		label(11, "PRIVATE CHANNEL   /   JUST NOW")
		accent(13, "You    /ask How do I get that key?")
		line(15, "Try Ctrl + click on the key. Or aim at it")
		line(16, "and press O to put it in your backpack.")
		put(18, 31, 60, bg, strings.Repeat("─", 47))
		put(19, 31, mint, bg, []string{"Standing by  ·  no model calls while idle", "F3  ·  walking to the stable", "You moved  ·  route cancelled", "F2  ·  view closed and pending work dropped"}[d.mode])
		label(21, []string{"F3 in game lets the helper act.", "Press a direction to interrupt the walk.", "Check the new scene before another move.", "Only the player can start sharing again."}[d.mode])
		action = []string{"Share control", "Move yourself", "End sharing", "Invite again"}[d.mode]
	case 1:
		heading("02   PLAY QUEUE")
		for i, g := range games {
			fg := dim
			icon := "·"
			if i == 1 {
				fg = peach
				icon = ">"
			} else if i == 0 {
				fg = mint
				icon = "+"
			}
			put(13+i, 3, fg, bg, icon+" "+g)
		}
		label(11, "THE PIT!   /   02 OF 09")
		accent(13, "One training bout. Bank the prize.")
		line(14, "Stop on low health. No player challenges.")
		for i, msg := range []string{"Check grants and available seat", "Fight one trainee", "Heal, bank, return to town", "Save notes and close owned console", "File checkout and verify receipt"} {
			fg, bullet := dim, "·"
			if i < d.turn {
				fg, bullet = mint, "+"
			} else if i == d.turn {
				fg, bullet = peach, ">"
			}
			put(16+i, 31, fg, bg, bullet+"  "+msg)
		}
		action = "Advance step"
		if d.turn == 4 {
			action = "File mock report"
		}
	case 2:
		heading("03   FEEDBACK")
		left(13, "BOARD DAY")
		put(14, 3, white, bg, "Dec 17   /   partial")
		left(16, "CHECKOUTS")
		put(17, 3, mint, bg, "7 saved   1 pending")
		left(19, "SYSOP VIEW")
		put(20, 3, white, bg, "Read-only profile")
		label(11, "THE PIT!   /   SAMPLE DIGEST")
		accent(13, "01   Ranged attacks   ·   2 of 3 players")
		line(15, "The fire command says out of range or ammo.")
		line(16, "Both players had arrows left.")
		label(18, "ACCEPTANCE CHECK")
		line(19, "Show the weapon range at purchase and")
		line(20, "distinguish an empty quiver from distance.")
		action = "Next view"
	}
	put(22, 3, 60, bg, strings.Repeat("─", 76))
	if d.tab < 2 {
		put(23, 3, peach, bg, "[Space] "+action)
	} else {
		put(23, 3, peach, bg, "[Tab] Next view")
	}
	put(23, 33, lilac, bg, "[M] Model")
	put(23, 49, rose, bg, "[X] Disconnect")
	put(23, 71, white, bg, "[Q] Exit")
	return buf.String() + "\x1b[0m"
}

func Run(graphics bool) error {
	fd := int(os.Stdin.Fd())
	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width < 80 || height < 24 {
		return errors.New("demo requires an interactive 80 x 24 terminal")
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, old)
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?7l\x1b[2J\x1b[H")
	defer fmt.Print("\x1b[0m\x1b[?7h\x1b[?25h\x1b[?1049l")
	if graphics {
		defer fmt.Print("\x1b_Ga=d,d=I,i=1907,q=2\x1b\\")
	}
	d := demo{}
	fmt.Print(banner(graphics))
	var k [1]byte
	for {
		fmt.Print(d.render())
		if _, err := io.ReadFull(os.Stdin, k[:]); err != nil {
			return err
		}
		if !d.key(k[0]) {
			return nil
		}
	}
}
