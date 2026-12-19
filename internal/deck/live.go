package deck

import (
	"fmt"
	"strings"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/service"
)

// Home is present only in the interactive launcher. It contains public
// labels for the selected profile, never its credentials or board URL.
type Home struct {
	LastReply                             func() string
	Catalog                               []link.Access
	Profile, Model, Problem, ModelProblem string
	Games                                 []string
	Owned, Multiple                       bool
}

// Player is the entire display projection. Never pass a question, receipt,
// account identifier, endpoint, credential or operator record here.
type Player struct {
	Home               *Home
	Helper             service.Snapshot
	Day                string
	Paused, Unreadable bool
	Jobs               []Visit
	Reports            []Receipt
}

type Visit struct {
	Game, State, Goal string
	Calls, Reserved   int
	Turns             *int
}

type Receipt struct {
	Game, State    string
	Filed, Pending int
}

type panel struct {
	width, height int
	Player
	game                    int
	tab, choice, page       int
	contrast                bool
	confirm, prompt, notice string
}

func (d *panel) refresh(p Player) {
	if p.Helper.Session != d.Helper.Session || (d.confirm == "model" && (d.choice >= len(p.Helper.Models) || p.Helper.Models[d.choice].Active || p.Helper.Models[d.choice].Left == 0)) {
		d.confirm = ""
		d.notice = ""
	}
	d.Player = p
}

func (d panel) exit() string {
	switch d.Helper.State {
	case "stopped":
		return "Helper stopped."
	case "unreachable":
		return "Helper status unknown. Detach leaves it alone."
	default:
		return "Helper service continues after detach."
	}
}

func (d *panel) key(k byte) (command string, quit bool) {
	if k >= 'A' && k <= 'Z' {
		k += 'a' - 'A'
	}
	if k == 'q' || k == 3 || k == 4 {
		return "", true
	}
	if d.Home != nil && d.Home.Catalog != nil {
		switch k {
		case 'j', '\t':
			d.page++
		case '\r', '\n', 'g':
			return "", true
		}
		return "", false
	}
	d.notice = ""
	if d.confirm != "" && !(k == 'm' && d.confirm == "model") {
		if k == 'y' {
			if d.confirm == "test" {
				return "test", true
			}
			command = d.confirm + " " + d.Helper.Session
			if d.confirm == "model" {
				command += " " + d.Helper.Models[d.choice].Name
			}
		}
		d.confirm = ""
		return command, false
	}
	if h := d.Home; h != nil && k == 'a' && d.tab == 0 && h.Profile != "" && h.Model != "" && h.Problem == "" && ((!h.Owned && d.Helper.State == "stopped") || (h.Owned && d.Helper.State == "available")) {
		return "ask", true
	}
	if h := d.Home; h != nil && !h.Owned {
		switch k {
		case 'b':
			if h.Multiple {
				return "next", true
			}
		case 'n':
			return "new", true
		case 'd':
			return "demo", true
		}
		if h.Profile == "" || h.Problem != "" {
			if (k == '\r' || k == '\n') && h.Profile == "" {
				return "new", true
			}
			return "", false
		}
		if d.Helper.State == "stopped" {
			switch k {
			case '\r', '\n', 'l':
				if d.tab != 0 {
					d.tab, d.page = 0, 0
					return "", false
				}
				if h.Model == "" {
					return "setup", true
				}
				if len(h.Games) == 0 {
					return "setup", true
				}
				if k == 'l' {
					return "start:" + h.Games[d.game], true
				}
				return "start", true
			case 16, 14:
				if d.tab == 0 && len(h.Games) > 0 {
					step := 1
					if k == 16 {
						step = -1
					}
					d.game = (d.game + step + len(h.Games)) % len(h.Games)
				}
				return "", false
			case 'i':
				return "setup", true
			case 'g':
				return "scan", true
			case 't':
				if h.Model == "" {
					return "setup", true
				}
				d.confirm, d.prompt = "test", "Send one test prompt?"
				return "", false
			case 'p', 'r', 's', 'x', 'm':
				d.notice = "Press Enter to start your helper first."
				return "", false
			}
		}
	}
	switch k {
	case '1', '2', '3':
		d.tab, d.page = int(k-'1'), 0
	case '\t':
		d.tab, d.page = (d.tab+1)%3, 0
	case 'j':
		d.page++
	case 'c':
		d.contrast = !d.contrast
	case 'p', 'r', 's', 'x', 'm':
		if d.Helper.Session == "" {
			d.notice = "Start companion run in another terminal."
			if d.Home != nil {
				d.notice = "Waiting for a connection to the helper."
			}
			break
		}
		switch k {
		case 'p':
			d.confirm, d.prompt = "pause", "Pause helper and cancel current work?"
		case 'r':
			d.confirm, d.prompt = "resume", "Reconnect helper for new invitations?"
		case 's':
			d.confirm, d.prompt = "stop", "Cancel work and end the helper process?"
		case 'x':
			d.confirm, d.prompt = "disconnect", "Leave board until [R] reconnects?"
		case 'm':
			if d.confirm == "" {
				for i, c := range d.Helper.Models {
					if c.Active {
						d.choice = i
					}
				}
			}
			for range d.Helper.Models {
				d.choice = (d.choice + 1) % len(d.Helper.Models)
				c := d.Helper.Models[d.choice]
				if c.Active || c.Left == 0 {
					continue
				}
				d.tab = 0
				d.confirm, d.prompt = "model", "Switch hints route? [M] Next"
				return "", false
			}
			d.notice = "No other configured model has calls left."
		}
	}
	return "", false
}

// Rows are self-contained and padded, so an update never erases neighboring
// content or leaves a tail behind when a label gets shorter.
type frame []string

func clip(text string, width int) string {
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, text)
	if len(text) > width {
		return text[:width-3] + "..."
	}
	return text
}

func (d panel) frame() frame {
	w, h := d.width, d.height
	if w == 0 {
		w, h = 80, 24
	}
	top := 6
	if h < 24 {
		top = 0
	}
	rows := h - top
	f := make(frame, h)
	blank := strings.Repeat(" ", w)
	style := func(fg, back int) string {
		if d.contrast {
			if back != bg {
				return "\x1b[0;1;7m"
			}
			if fg != dim {
				return "\x1b[0;1m"
			}
			return "\x1b[0m"
		}
		return fmt.Sprintf("\x1b[0;38;5;%d;48;5;%dm", fg, back)
	}
	for i := top; i < h; i++ {
		f[i] = style(dim, bg) + blank
	}
	put := func(n, fg int, text string) {
		f[top+n] = style(fg, bg) + fmt.Sprintf("  %-*s", w-2, clip(text, w-4))
	}
	if d.Home != nil && d.Home.Catalog != nil {
		d.catalogFrame(w, rows, put)
		return f
	}
	picker := d.Home != nil && d.Home.Profile != "" && d.Home.Problem == "" && !d.Home.Owned && d.Helper.State == "stopped" && d.tab == 0
	row := func(y, fg int, text string) {
		n := y - 7
		if n >= 15 {
			n += rows - 18
		} else if picker && n >= 5 {
			if n <= 10 {
				n += min(2, (rows-18)/3)
			} else {
				n += min(4, rows-18)
			}
			if fg == mint && y <= 17 {
				span := min(54, w-4)
				f[top+n] = style(dim, bg) + "  " + style(bg, mint) + fmt.Sprintf("%-*s", span, clip(text, span)) + style(dim, bg) + strings.Repeat(" ", w-span-2)
				return
			}
		} else if n >= 5 && d.tab == 0 {
			n += (n - 4) * (rows - 18) / 11
		}
		put(n, fg, text)
	}
	label := "PLAYER  /  PAIRED PROFILE"
	if d.Home != nil {
		label = "PROFILE  /  " + d.Home.Profile
		if d.Home.Profile == "" {
			label = "AFTERBAUD COMPANION   /   GET STARTED"
		}
	}
	header := label
	if d.Helper.State != "" {
		header = fmt.Sprintf("%-*sHELPER  /  %s", w/2, clip(label, w/2-2), d.Helper.State)
	}
	f[top] = style(white, 55) + fmt.Sprintf("  %-*s", w-2, clip(header, w-3))
	f[top+2] = style(dim, bg) + "  "
	span := (w - 14) / 3
	for i, title := range []string{"Live Link", "Night Shift", "Reports"} {
		fg, back, mark := dim, bg, " "
		if d.tab == i {
			fg, back, mark = bg, mint, ">"
		}
		f[top+2] += style(fg, back) + fmt.Sprintf("%-*s", span, clip(fmt.Sprintf("%s[%d] %s", mark, i+1, title), span))
	}
	f[top+2] += style(lilac, bg) + fmt.Sprintf("%-*s", w-2-span*3, " [Tab] Next")
	f[top+3] = style(60, bg) + "  " + strings.Repeat("─", w-4) + "  "
	f[h-3] = f[top+3]
	row(23, peach, "[P] Pause  [R] Resume  [S] Stop  [X] Disconnect  [M] Model")
	row(24, white, "[C] Contrast   [Q] Detach   "+d.exit())
	pending, filed, unknown := 0, 0, 0
	for _, r := range d.Reports {
		pending += r.Pending
		filed += r.Filed
		if r.State == "unavailable" {
			unknown++
		}
	}
	totals := fmt.Sprintf("%d filed / %d pending", filed, pending)
	if unknown > 0 {
		totals += fmt.Sprintf(" / %d unknown", unknown)
	}
	if d.Unreadable {
		totals += " / shift unavailable"
	}
	shift := d.Day
	if shift == "" {
		shift = "No visits yet"
	}
	if d.Unreadable {
		shift = "Status unavailable"
	}
	if d.Paused {
		shift += "  /  PAUSED"
	}
	capacity := rows - 9
	page := func(n int) int {
		if n <= capacity {
			return 0
		}
		pages := (n + capacity - 1) / capacity
		index := d.page % pages
		row(22, lilac, fmt.Sprintf("[J] More   /   Page %d of %d", index+1, pages))
		return index * capacity
	}
	switch d.tab {
	case 0:
		row(11, rose, "01   LIVE LINK     /     PRIVATE ADVICE")
		goal := "Waiting for a private request"
		switch d.Helper.State {
		case "thinking":
			goal = "Processing a private request"
		case "available":
		case "stopped":
			goal = "Start companion run in another terminal"
		case "paused", "disconnected":
			goal = "Press R to reconnect for new invitations"
		case "unreachable":
			goal = "Check companion status and service version"
		default:
			goal = "Waiting for the helper to become available"
		}
		row(13, white, "OBJECTIVE      "+goal)
		for _, c := range d.Helper.Models {
			if c.Active {
				row(15, white, "HINTS MODEL    "+c.Name+" / "+c.Model)
				if c.Left < 0 {
					row(16, mint, "MODEL          "+location(c)+"   /   No call limit")
				} else {
					row(16, mint, fmt.Sprintf("CALL BUDGET    %d left   /   %s", c.Left, location(c)))
				}
			}
		}
		for _, job := range d.Jobs {
			if job.State == "running" {
				shift += " / " + job.Game + " / " + job.Goal
				break
			}
		}
		row(18, lilac, "NIGHT SHIFT    "+shift)
		row(19, lilac, "CHECKOUTS      "+totals)
		row(21, dim, "Private questions stay hidden. Keys below control the helper only.")
		if d.confirm == "model" {
			c := d.Helper.Models[d.choice]
			row(13, peach, "NEW ROUTE   "+c.Name)
			row(15, white, "NEW MODEL   "+c.Model)
			if c.Left < 0 {
				row(16, mint, location(c)+" / No call limit")
			} else {
				row(16, mint, fmt.Sprintf("%s   /   %d calls left", location(c), c.Left))
			}
			row(18, white, "Future private requests go to this provider.")
			row(19, white, "Active work is cancelled. A running helper reconnects.")
			row(21, dim, "Paused and disconnected helpers stay offline.")
		}
	case 1:
		row(11, rose, "02   NIGHT SHIFT    /    "+shift)
		row(12, dim, "GAME            STATE           CALLS  TURNS   OBJECTIVE")
		first := page(len(d.Jobs))
		for i, j := range d.Jobs[first:min(first+capacity, len(d.Jobs))] {
			fg := white
			if j.State == "running" {
				fg = mint
			}
			turns := "--"
			if j.Turns != nil {
				turns = fmt.Sprint(*j.Turns)
			}
			calls := fmt.Sprint(j.Calls)
			if j.Reserved > 0 {
				calls = fmt.Sprintf("~%d", j.Reserved)
			}
			put(6+i, fg, fmt.Sprintf("%-15s %-15s %-6s %-7s%s", j.Game, j.State, calls, turns, j.Goal))
		}
		if len(d.Jobs) == 0 {
			row(15, dim, "Run companion night preview to review a plan.")
		}
	case 2:
		row(11, rose, "03   PLAYER CHECKOUTS    /    "+totals)
		row(12, dim, "LATEST SHIFT + PINNED VISIT       FILED      PENDING      DELIVERY")
		first := page(len(d.Reports))
		for i, r := range d.Reports[first:min(first+capacity, len(d.Reports))] {
			fg := white
			if r.Pending > 0 {
				fg = peach
			}
			if r.State == "unavailable" {
				put(6+i, rose, fmt.Sprintf("%-33s %-10s %-12s %s", r.Game, "--", "--", r.State))
			} else {
				put(6+i, fg, fmt.Sprintf("%-33s %-10d %-12d %s", r.Game, r.Filed, r.Pending, r.State))
			}
		}
		if len(d.Reports) == 0 {
			row(15, dim, "Use dashboard -id VISIT to include an individual checkout.")
		}
	}
	if d.Home != nil {
		d.homeFrame(row)
	}
	if d.confirm != "" {
		row(23, peach, clip(d.prompt, w-31)+"   [Y] Confirm   [N] Cancel")
	} else if d.notice != "" {
		row(22, mint, d.notice)
	}
	return f
}

func location(c model.Choice) string {
	if c.Local {
		return "loopback"
	}
	return "remote"
}

func (f frame) diff(old frame) string {
	var b strings.Builder
	for i, line := range f {
		if line != "" && (i >= len(old) || line != old[i]) {
			fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[0m", 1+i, line)
		}
	}
	return b.String()
}
