package deck

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/service"
)

func TestLiveFrames(t *testing.T) {
	p := Player{Helper: service.Snapshot{Session: "secret", State: "available", Models: []model.Choice{
		{Name: "desktop", Model: "mini", Local: true, Active: true, Left: 5},
		{Name: "remote", Model: "bad\x1b[2J" + strings.Repeat("X", 200), Left: 2},
	}}}
	for range 11 {
		p.Jobs = append(p.Jobs, Visit{Game: "thepit", State: "running", Goal: "fight trainee"})
		p.Reports = append(p.Reports, Receipt{Game: "thepit", State: "needs approval", Pending: 1})
	}
	d := panel{Player: p}
	initial := d.frame()
	if initial.diff(initial) != "" {
		t.Fatal("idle screen redraw")
	}
	d.Helper.State = "thinking"
	update := d.frame().diff(initial)
	t.Logf("ANSI startup %d bytes, Kitty startup %d bytes, idle 0, available to thinking %d bytes", len(banner(false))+len(initial.diff(frame{})), len(banner(true))+len(initial.diff(frame{})), len(update))
	if len(update) > 250 || !strings.Contains(update, "thinking") || strings.Contains(update, "\x1b_G") || strings.Contains(update, "\x1b[2J") {
		t.Fatalf("unexpected update %q", update)
	}
	sgr := regexp.MustCompile("\x1b\\[[0-9;]+m")
	for _, key := range []byte("123jcmnspnxnrn") {
		d.key(key)
		for y, row := range d.frame()[6:] {
			plain := sgr.ReplaceAllString(row, "")
			if strings.ContainsAny(plain, "\x1b\r\n") || strings.Contains(plain, "secret") || utf8.RuneCountInString(plain) != 80 {
				t.Fatalf("key %c row %d: %q", key, y+7, plain)
			}
		}
	}
}

func TestConfirmation(t *testing.T) {
	p := Player{Helper: service.Snapshot{Session: "first", State: "paused", Models: []model.Choice{{Name: "one", Active: true}, {Name: "two", Left: 1}}}}
	d := panel{Player: p}
	for key, verb := range map[byte]string{'m': "model first two", 's': "stop first", 'p': "pause first", 'x': "disconnect first", 'r': "resume first"} {
		if c, _ := d.key(key); c != "" {
			t.Fatal("no confirmation")
		}
		if c, _ := d.key('n'); c != "" {
			t.Fatal("cancel acted")
		}
		d.key(key)
		if c, _ := d.key('y'); c != verb {
			t.Fatal(c, verb)
		}
	}
	d.key('m')
	p.Helper.Session = "second"
	d.refresh(p)
	if c, _ := d.key('y'); c != "" {
		t.Fatal("stale confirmation")
	}
}

func TestHomeFrames(t *testing.T) {
	sgr := regexp.MustCompile("\x1b\\[[0-9;]+m")
	d := panel{Player: Player{Home: &Home{}}}
	frameText := func() string {
		t.Helper()
		var screen strings.Builder
		for i, line := range d.frame()[6:] {
			plain := sgr.ReplaceAllString(line, "")
			if utf8.RuneCountInString(plain) != 80 || strings.ContainsRune(plain, '\x1b') {
				t.Fatalf("bad home row %d: %q", i+7, plain)
			}
			screen.WriteString(plain)
		}
		return screen.String()
	}
	if !strings.Contains(frameText(), "GET STARTED") {
		t.Fatal("missing first run instructions")
	}
	d.Home.Profile = "home"
	d.Home.Games = []string{"exultimate", "thepit"}
	d.Helper.State = "stopped"
	if action, leave := d.key('\r'); !leave || action != "setup" {
		t.Fatal("Enter should set up a missing model")
	}
	d.Home.Model = "example"
	d.key(14)
	if action, quit := d.key('\r'); !quit || action != "start" || !strings.Contains(frameText(), "Listen for all games") {
		t.Fatal("Enter narrowed the profile", action)
	}
	if action, quit := d.key('l'); !quit || action != "start:thepit" {
		t.Fatal(action)
	}
	if text := frameText(); !strings.Contains(text, "The PIT!") || !strings.Contains(text, "Press ?") {
		t.Fatal("next game shortcut missing")
	}
	d.Home.Owned = true
	d.Helper.State = "available"
	if !strings.Contains(frameText(), "Stop helper and quit") {
		t.Fatal("unclear exit behavior")
	}
}

func TestResponsiveDashboard(t *testing.T) {
	sgr := regexp.MustCompile("\x1b\\[[0-9;]+m")
	for _, size := range [][2]int{{60, 18}, {80, 24}, {132, 40}} {
		w, h := size[0], size[1]
		home := &Home{Profile: "home", Model: "small", Games: []string{"lord-native"}}
		d := panel{width: w, height: h, Player: Player{Home: home, Helper: service.Snapshot{State: "stopped"}}}
		for _, footer := range []string{"[Q] Quit", "[J] More"} {
			f := d.frame()
			if len(f) != h || !strings.Contains(f[h-1], footer) {
				t.Fatalf("%dx%d missing %s: %q", w, h, footer, f[len(f)-1])
			}
			for i, line := range f {
				if line != "" && utf8.RuneCountInString(sgr.ReplaceAllString(line, "")) != w {
					t.Fatalf("%dx%d row %d: %q", w, h, i, line)
				}
			}
			home.Catalog = make([]link.Access, 42)
		}
	}
}
