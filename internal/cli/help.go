package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

type display struct {
	io.Writer
	color       bool
	interactive bool
	width       int
}

type displayKey struct{}

func output(ctx context.Context) display {
	d, ok := ctx.Value(displayKey{}).(display)
	if !ok {
		return display{Writer: os.Stdout, width: 80}
	}
	return d
}

func terminal(f *os.File, mode string) display {
	fd := int(f.Fd())
	width := 80
	tty := term.IsTerminal(fd)
	if tty {
		if cols, _, err := term.GetSize(fd); err == nil && cols > 0 {
			width = min(96, max(36, cols))
		}
	}
	auto := tty && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return display{Writer: f, color: mode == "always" || (mode == "auto" && auto), width: width, interactive: tty}
}

func (d display) paint(style, text string) string {
	if !d.color {
		return text
	}
	return "\033[" + style + "m" + text + "\033[0m"
}

func (d display) title(topic string) {
	title := d.paint("1;36", "AFTERBAUD") + d.paint("1", "  COMPANION")
	if topic != "" {
		separator := "  /  "
		if len("AFTERBAUD  COMPANION"+separator+topic) > d.width {
			separator = "\n"
		}
		title += separator + d.paint("1;33", topic)
	}
	fmt.Fprintln(d, title)
}

func (d display) heading(title string) {
	fmt.Fprintln(d, "\n"+d.paint("1;35", strings.ToUpper(title)))
}

// All manual text is ASCII. Wrap before styling so escape sequences never
// count toward column widths. Continue long examples as shell commands.
func (d display) line(label, body string, indent int, shell bool) {
	prefix := "  "
	if label != "" {
		prefix += d.paint("36", label)
		stack := len(label)+4 > indent || d.width-indent < 28
		for _, word := range strings.Fields(body) {
			if len(word) > d.width-indent {
				stack = true
				break
			}
		}
		if stack {
			fmt.Fprintln(d, prefix)
			indent = 4
			prefix = "    "
		} else {
			prefix += strings.Repeat(" ", indent-2-len(label))
		}
	}
	width, end := d.width-indent, ""
	if shell {
		width -= 2
		end = " \\"
	}
	var line string
	emit := func(suffix string) {
		if shell {
			line = d.paint("32", line+suffix)
		}
		fmt.Fprintln(d, prefix+line)
		if shell {
			indent = 4
			width = d.width - indent - 2
		}
		prefix = strings.Repeat(" ", indent)
		line = ""
	}
	for _, word := range strings.Fields(body) {
		if line != "" && len(line)+1+len(word) > width {
			emit(end)
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	emit("")
}

// Pair short entries on a standard BBS screen. Longer commands keep a
// full row, and narrow terminals retain the original wrapping summaries.
var indexLabels = map[string]string{
	"version": "Build information", "demo": "Offline dashboard", "dashboard": "Attach to player service", "config": "Local settings", "scan": "Check game access",
	"init": "Set up board and LLM", "model": "Check a model route",
	"feedback": "Build SysOp feedback", "night": "Schedule game visits", "play": "Run one game objective", "ask": "Ask across games", "run": "Start a live helper", "listen": "Legacy game advice",
	"status": "Check helper state", "pause": "Suspend the helper", "resume": "Reconnect the helper", "stop": "End the helper",
	"notebook": "Player notes and goals", "journal": "Check pending actions", "report": "Review a game report", "outbox": "Verify report delivery",
}

func (d display) commandRows(names []string) {
	for len(names) > 0 {
		name := names[0]
		names = names[1:]
		if d.width >= 80 && len(names) > 0 && indexLabels[name] != "" && indexLabels[names[0]] != "" {
			next := names[0]
			names = names[1:]
			fmt.Fprintf(d, "  %s%-*s  %s%s\n", d.paint("36", fmt.Sprintf("%-12s", name)), d.width/2-14, indexLabels[name], d.paint("36", fmt.Sprintf("%-12s", next)), indexLabels[next])
			continue
		}
		d.line(name, commands[name].summary, 14, false)
	}
}

func (d display) overview() {
	d.title("")
	d.line("", "companion   Open the player dashboard", 2, false)
	d.line("", "companion [--color=auto|always|never] COMMAND [options]", 2, false)
	for _, group := range groups {
		fmt.Fprintln(d, d.paint("1;35", strings.ToUpper(group.title)))
		d.commandRows(group.names)
	}
	d.line("Guides", "companion help COMMAND [ACTION] | start | environment | all", 14, false)
}

func (d display) help(topic string) error {
	if topic == "" || topic == "help" || helpFlag(topic) {
		d.overview()
		return nil
	}
	if topic == "all" {
		d.overview()
		fmt.Fprintln(d)
		d.start()
		for _, group := range groups {
			for _, name := range group.names {
				fmt.Fprintln(d)
				if err := d.help(name); err != nil {
					return err
				}
				for _, action := range children[name] {
					fmt.Fprintln(d)
					if err := d.help(name + " " + action); err != nil {
						return err
					}
				}
			}
		}
		fmt.Fprintln(d)
		d.environment()
		return nil
	}
	if topic == "start" {
		d.start()
		return nil
	}
	if topic == "environment" {
		d.environment()
		return nil
	}
	p, ok := pages[topic]
	if !ok {
		return errors.New("unknown help topic")
	}
	d.title(topic)
	d.line("", p.description, 2, false)
	d.heading("Usage")
	d.line("", "companion "+topic+" "+p.syntax, 2, false)
	if actions := children[topic]; len(actions) > 0 {
		d.heading("Actions")
		for _, action := range actions {
			desc, _, _ := strings.Cut(pages[topic+" "+action].description, ". ")
			d.line(action, strings.TrimSuffix(desc, ".")+".", 14, false)
		}
	}
	switch topic {
	case "dashboard":
		d.heading("Keys")
		d.line("1  2  3  Tab", "Live Link, Night Shift and Reports.", 18, false)
		d.line("P  R  S  X", "Pause, resume, stop or disconnect the helper.", 18, false)
		d.line("M  Y  N", "Cycle hints models, confirm or cancel.", 18, false)
		d.line("C  Q", "Toggle high contrast or detach. The service continues.", 18, false)
	case "demo":
		d.heading("Keys")
		d.line("1  2  3  Tab", "Switch between Live link, Night shift and Reports.", 18, false)
		d.line("Space", "Advance a sample scenario.", 18, false)
		d.line("M  /  X", "Change the model label or simulate disconnect.", 18, false)
		d.line("Q", "Quit the demo.", 18, false)
	case "config":
		d.heading("Settings")
		if d.width >= 46 {
			d.line("Location", "~/.config/afterbaud-companion/config.toml", 16, false)
		} else {
			d.line("Location", "Run companion config path.", 16, false)
		}
		d.line("[dashboard]", "auto_listen defaults to true. Set it to false to wait for Enter.", 16, false)
		d.line("[board]", "url and token or token_file", 16, false)
		d.line("[model]", "url, api, name and optional key or key_file", 16, false)
		d.line("", "Credentials are plaintext. Use chmod 600 on TOML and secret files. Relative secret paths start beside the TOML file. See companion help environment for overrides.", 2, false)
	}
	flags := optionsFor(topic)
	first := true
	flags.VisitAll(func(f *flag.Flag) {
		if first {
			d.heading("Options")
			first = false
		}
		arg, desc := flag.UnquoteUsage(f)
		if f.Name == "game" && topic != "ask" && topic != "run" {
			desc += " Selects a sole choice or prompts in a terminal."
		} else if f.DefValue != "" && f.DefValue != "-1" && f.DefValue != "0" && f.DefValue != "false" {
			desc += " (default " + f.DefValue + ")"
		}
		d.line(strings.TrimSpace("-"+f.Name+" "+strings.ToUpper(arg)), desc, 22, false)
	})
	d.heading("Examples")
	for _, example := range p.examples {
		d.line("", "companion "+example, 2, true)
	}
	if len(children[topic]) > 0 {
		fmt.Fprintln(d)
		d.line("", "Use companion help "+topic+" ACTION for details.", 2, false)
	}
	return nil
}

func (d display) environment() {
	d.title("environment")
	d.line("", "Explicit flags take priority. Nonempty environment values override TOML defaults. Existing player profiles keep their board endpoint and key reference.", 2, false)
	d.heading("Settings files")
	d.line("COMPANION_CONFIG", "Explicit TOML path. The file must exist when loading settings.", 26, false)
	d.line("XDG_CONFIG_HOME", "Absolute root instead of ~/.config, including on macOS.", 26, false)
	d.heading("Board and model")
	d.line("AFTERBAUD_MCP_URL", "Board /mcp endpoint (board.url). Use HTTPS off loopback.", 26, false)
	d.line("AFTERBAUD_MCP_TOKEN", "Private player key (board.token or board.token_file).", 26, false)
	d.line("COMPANION_MODEL_URL", "Server address or full endpoint (model.url).", 26, false)
	d.line("COMPANION_MODEL_API", "Use chat, responses or messages (model.api).", 26, false)
	d.line("COMPANION_MODEL", "Installed model ID (model.name).", 26, false)
	d.line("COMPANION_MODEL_KEY", "Optional model credential (model.key or model.key_file). Use a separate key from the board.", 26, false)
	d.line("COMPANION_MODELS", "Named model profiles JSON file. Takes precedence over single-model settings unless -models selects another file.", 26, false)
	d.heading("SysOp process only")
	d.line("AFTERBAUD_SYSOP_URL", "Board /mcp endpoint for feedback fetch.", 26, false)
	d.line("AFTERBAUD_SYSOP_TOKEN", "Key limited to @board admin-read. Keep separate from player and model settings.", 26, false)
	d.heading("Color")
	d.line("NO_COLOR", "Set a nonempty value to disable automatic colors. Pipes and TERM=dumb also use plain text.", 18, false)
	d.line("--color", "Before the command choose auto, always or never. --no-color means never. The fullscreen demo has its own graphics.", 18, false)
}

func (d display) start() {
	d.title("first connection")
	d.line("", "Run companion without arguments to open the dashboard. Press Enter to pair your first board. Press D for the offline demo.", 2, false)
	d.heading("1   Set up your player")
	d.line("", "Create a player key in Afterbaud with P, then 5, then A. Paste it at the hidden prompt and pick games by number. Choose a model for hints and daily play.", 2, false)
	d.heading("2   Ask for help")
	d.line("", "Companion automatically listens across enabled games after setup and on launch. Press A for a private question or J for in-game shortcuts.", 2, false)
	d.heading("3   Manage the helper")
	d.line("", "S then Y stops the helper. Enter starts it again. To start manually every time, set auto_listen = false under [dashboard] in config.toml.", 2, false)
	d.line("", "While stopped, use B to switch profiles, G to scan games, I to change model settings or T to send one potentially billable test question.", 2, false)
	d.line("", "Q quits and stops a helper started here. A separately started helper keeps running.", 2, false)
	d.heading("Separate terminals")
	d.line("", "To run the helper independently, use these in two terminals.", 2, false)
	d.line("", "companion run -profile home -name Laptop", 2, true)
	d.line("", "companion dashboard -profile home", 2, true)
}
