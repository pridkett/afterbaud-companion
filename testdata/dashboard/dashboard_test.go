// Exercise the real dashboard binary, control socket and local records
// without a player account, board, model endpoint or external credentials.
package dashboard

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/night"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
	"afterbaud-companion/internal/service"
)

func TestDashboard(t *testing.T) {
	for _, name := range []string{"ansi", "kitty"} {
		t.Run(name, func(t *testing.T) { exercise(t, name) })
	}
}

func exercise(t *testing.T, name string) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("AFTERBAUD_SYSOP_TOKEN", "secret-sysop")
	p := profile.Profile{BoardID: "secret-board", AccountID: "secret-player", Endpoint: "https://example.invalid", KeyRef: "env:AFTERBAUD_MCP_TOKEN", Games: []string{"lord", "thepit"}}
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	const day = "2026-12-17"
	if err := report.Save(p, "secret-id", report.Visit{Game: "lord", Day: day, Status: "finished"}, report.Preview); err != nil {
		t.Fatal(err)
	}
	binding, _ := json.Marshal([2]string{p.BoardID, p.AccountID})
	dir, err := ledger.Open("night", ledger.Digest(binding))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(struct {
		night.Status
		Binding string
	}{night.Status{ID: "secret-run", Day: day, Jobs: []night.Job{
		{Game: "lord", State: "finished", Visit: "secret-id", Recap: "secret-recap", Report: "secret-report"},
		{Game: "thepit", State: "running", Reserved: 3},
	}}, ledger.Digest(binding)})
	if err = ledger.Write(dir, "run.v1", data); err != nil {
		t.Fatal(err)
	}
	dir.Close()
	first := model.Profile{Endpoint: "http://127.0.0.1/secret-path", Model: "small", CallBudget: 10, ContextBytes: 2000, MaxTokens: 100, Timeout: "1s"}
	second := first
	second.Model = "large"
	second.CallBudget = 2
	router, err := model.New(model.Config{Profiles: map[string]model.Profile{"desktop": first, "laptop": second}, Tasks: map[model.Task]string{model.Hints: "desktop"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	done := make(chan error, 1)
	ready := make(chan struct{})
	go func() {
		initial := true
		done <- service.RunWithModels(ctx, "default", func(ctx context.Context, status func(string)) error {
			if initial {
				status("available")
				initial = false
				close(ready)
			} else {
				status("thinking")
			}
			<-ctx.Done()
			return ctx.Err()
		}, router)
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	marker := "wait A F T E R B A U D"
	if name == "kitty" {
		marker = "wait-images 1"
	}
	script := marker + "\n" + `wait 10 left
expect available
expect desktop / small
keys 2
wait 02   NIGHT SHIFT
wait running
keys 3
wait needs approval
expect 1 pending
keys 1
wait Private questions
keys p
wait Confirm
keys y
wait HELPER  /  paused
keys m
wait NEW MODEL
wait large
keys y
wait laptop / large
wait 2 left
expect HELPER  /  paused
keys r
wait Confirm
keys y
wait Processing a private request
keys x
wait Confirm
keys y
wait HELPER  /  disconnected
resize 54 16
wait Resize to 60 x 18
resize 64 18
wait disconnected
resize 100 30
sleep 250ms
wait HELPER  /  disconnected
resize 80 24
sleep 200ms
wait Private questions
keys c
keys r
wait Confirm
keys y
wait HELPER  /  thinking
keys s
wait Confirm
keys n
wait [P] Pause
expect Helper service continues
keys q
wait Terminal restored
wait-exit
`
	cast := filepath.Join(root, "dashboard.cast")
	// macOS marks input pending when returning to canonical mode. Start
	// after that transition so stty compares the same kernel state.
	cmd := exec.CommandContext(ctx, "agentterm", "run", "--profile", name,
		"--env", "COMPANION_DASHBOARD_TEST_BIN="+os.Getenv("COMPANION_DASHBOARD_TEST_BIN"),
		"--env", "HOME="+root, "--env", "XDG_CONFIG_HOME="+root, "--env", "AFTERBAUD_SYSOP_TOKEN=secret-sysop",
		"--record", cast, "--out", root, "--dir", root, "--", "sh", "-ec", `stty -icanon; stty icanon; old=$(stty -g)
"$COMPANION_DASHBOARD_TEST_BIN" dashboard -kitty
test "$(stty -g)" = "$old"
echo Terminal restored`)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(cast)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-") || !strings.Contains(string(raw), "Dashboard closed. Helper service continues") {
		t.Fatal("unexpected output or missing detach notice")
	}
	want := 0
	if name == "kitty" {
		want = 1
	}
	if name == "kitty" && strings.Count(string(raw), "a=p,i=1907") < 2 {
		t.Fatal("lost banner placements on resize")
	}
	if n := strings.Count(string(raw), "a=T,q=2,f=100"); n != want {
		t.Fatalf("got %d image uploads, expected %d", n, want)
	}
	if state, err := service.Control(ctx, "default", "status"); err != nil || state != "thinking" {
		t.Fatal(state, err)
	}
	if _, err := service.Control(ctx, "default", "stop"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
