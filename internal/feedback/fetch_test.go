package feedback

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPlan(t *testing.T) {
	root := t.TempDir()
	today := "2026-03-01"
	b, pull, err := plan(root, today, "")
	if err != nil || !b.FirstRun || len(pull) != 30 || pull[0] != "2026-01-31" || pull[29] != today {
		t.Fatalf("first run %+v %v %v", b, pull, err)
	}
	for stamp, meta := range map[string]string{
		"20260128": "<!-- feedback-meta: complete=true -->",
		"20260130": "<!-- feedback-meta: complete=false -->",
		"20260201": "<!-- feedback-meta: complete=true -->",
		"20260228": "old file without metadata",
		"20260229": "invalid date",
	} {
		if err := os.WriteFile(filepath.Join(root, "FEEDBACK_"+stamp+".md"), []byte(meta), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, pull, err = plan(root, today, "")
	if err != nil || b.FirstRun || len(pull) != 29 || slices.Contains(pull, "2026-02-01") || !slices.Equal(b.Unrecoverable, []string{"2026-01-29", "2026-01-30"}) {
		t.Fatalf("gaps %+v %v %v", b, pull, err)
	}
	b, pull, err = plan(root, today, "2026-02-01")
	if err != nil || !slices.Equal(pull, []string{"2026-02-01"}) || len(b.Unrecoverable) > 0 {
		t.Fatal("named refresh")
	}
	b, pull, err = plan(root, today, "2026-01-30")
	if err != nil || len(pull) > 0 || !slices.Equal(b.Unrecoverable, []string{"2026-01-30"}) {
		t.Fatal("expired day")
	}
	for _, day := range []string{"2026-03-02", "2026-02-29", "bad"} {
		if _, _, err := plan(root, today, day); err == nil {
			t.Fatal("accepted", day)
		}
	}
}

func TestPrivateStorage(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	player := filepath.Join(config, "afterbaud-companion", "notebook-test")
	root := filepath.Join(base, "sysop")
	for _, dir := range []string{player, root} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if privateRoot(player) == nil {
		t.Fatal("accepted player notebook")
	}
	if err := save(root, Batch{BoardID: "board", PulledAt: time.Now(), Today: "2026-03-01", Days: []Day{{Day: "2026-03-01"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("accepted games:null as quiet")
	}
	if err := save(root, Batch{BoardID: "board", PulledAt: time.Now(), Today: "2026-03-01"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, snapshot)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("wrong snapshot permissions")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("accepted exposed snapshot")
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if privateRoot(root) == nil {
		t.Fatal("accepted shared directory")
	}
}
