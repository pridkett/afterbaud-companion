package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func render(t *testing.T, args []string, color bool, width int) string {
	t.Helper()
	var b bytes.Buffer
	err := dispatch(t.Context(), args, display{Writer: &b, color: color, width: width})
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	return b.String()
}

func TestVersion(t *testing.T) {
	t.Setenv("COMPANION_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
	want := "companion " + version + " " + revision + " " + runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version() + "\n"
	for _, cmd := range []string{"version", "--version"} {
		if got := render(t, []string{cmd}, true, 80); got != want {
			t.Errorf("%s: got %q, want %q", cmd, got, want)
		}
	}
}

func TestManualCoverage(t *testing.T) {
	// No help path should load credentials, start the demo, run a model
	// check, contact a board or write the config template.
	path := filepath.Join(t.TempDir(), "missing.toml")
	t.Setenv("COMPANION_CONFIG", path)
	t.Setenv("COMPANION_MODEL_KEY", "private-marker")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "private-marker")
	index := render(t, []string{"--help"}, false, 80)
	full := render(t, []string{"help", "all"}, false, 80)
	if strings.Count(index, "\n") > 23 || strings.Contains(full, "private-marker") {
		t.Fatal("overview overflowed or manual exposed credentials")
	}
	for name := range commands {
		if !strings.Contains(index, "  "+name+" ") {
			t.Errorf("index missing %s", name)
		}
		topics := []string{name}
		for _, sub := range children[name] {
			topics = append(topics, name+" "+sub)
		}
		for _, topic := range topics {
			t.Run(topic, func(t *testing.T) {
				path := strings.Fields(topic)
				want := render(t, append([]string{"help"}, path...), false, 80)
				for _, flagName := range []string{"-h", "--help"} {
					if got := render(t, append(path, flagName), false, 80); got != want {
						t.Errorf("inconsistent %s output", flagName)
					}
				}
				for _, section := range []string{"USAGE", "companion " + topic, "EXAMPLES"} {
					if !strings.Contains(want, section) {
						t.Errorf("missing %s", section)
					}
				}
				if !strings.Contains(full, want) {
					t.Error("not in full manual")
				}
				optionsFor(topic).VisitAll(func(f *flag.Flag) {
					if !strings.Contains(want, "  -"+f.Name) {
						t.Errorf("undocumented flag %s", f.Name)
					}
				})
			})
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("help wrote settings")
	}
}

func TestHelpLayout(t *testing.T) {
	args := []string{"help", "all"}
	ansi := regexp.MustCompile("\x1b\\[[0-9;]+m")
	for _, width := range []int{36, 48, 80, 96} {
		plain := render(t, args, false, width)
		color := render(t, args, true, width)
		if strings.Contains(plain, "\033") || color == plain || ansi.ReplaceAllString(color, "") != plain {
			t.Fatal("color changed help text")
		}
		for _, line := range strings.Split(plain, "\n") {
			if len(line) > width {
				t.Errorf("%d columns: %q", width, line)
			}
		}
	}
}

func TestCLIColorsAndErrors(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t.Setenv("NO_COLOR", "1")
	for arg, want := range map[string]bool{"--no-color": false, "--color=auto": false, "--color=always": true, "--color=never": false} {
		mode, args, err := globalOptions([]string{arg, "help"})
		if err != nil || len(args) != 1 || args[0] != "help" || terminal(f, mode).color != want {
			t.Errorf("color option %s", arg)
		}
	}
	t.Setenv("COMPANION_CONFIG", f.Name())
	if got := render(t, []string{"config", "path"}, true, 80); got != f.Name()+"\n" {
		t.Error("decorated config path")
	}
	for _, args := range [][]string{{"help", "private-marker"}, {"private-marker"}, {"model", "show", "-private-marker"}, {"listen", "-limit", "private-marker"}} {
		var b bytes.Buffer
		d := display{Writer: &b, width: 80}
		err := dispatch(t.Context(), args, d)
		if err == nil {
			t.Fatal("accepted invalid command or flag")
		}
		diagnostic(d, args, err)
		if strings.Contains(b.String(), "private-marker") || !strings.Contains(b.String(), "companion help") {
			t.Fatal("unsafe or missing help hint")
		}
	}
}
