package transport

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Each command starts a new process. A successful recovery requires the
// private ledger on disk and one exact checkout in the actual board store.
func TestOutboxLostReceipt(t *testing.T) {
	f := newFixture(t, "thepit")
	f.setup(t)
	run := func(op, verb, input, want string, fail bool) {
		t.Helper()
		cmd := f.companion(t, "", op, verb, "-id", "visit")
		cmd.Stdin = strings.NewReader(input)
		data, err := cmd.CombinedOutput()
		if (err != nil) != fail || !bytes.Contains(data, []byte(want)) {
			t.Fatalf("%s %s: %v: %s", op, verb, err, strings.ReplaceAll(string(data), f.token, "[redacted]"))
		}
	}
	day := time.Now().Format(time.DateOnly)
	lookup := f.companion(t, "", "outbox", "day", "-game", "thepit")
	if got, err := lookup.Output(); err != nil || strings.TrimSpace(string(got)) != day {
		t.Fatal("wrong board day", err)
	}
	visit := fmt.Sprintf(`{"game":"thepit","day":%q,"status":"blocked","harness":"Companion"}`, day)
	run("report", "preview", visit, "preview", false)
	run("report", "file", "", "file", false)
	f.loseReport.Store(true)
	run("outbox", "send", "", "receipt missing", true)
	run("outbox", "review", "", `"filed":0`, false)
	run("outbox", "reconcile", "", `"filed":1`, false)
	run("outbox", "retry", "", `"filed":1`, false)
	if n := f.reports.Load(); n != 1 {
		t.Fatalf("got %d report calls, want one", n)
	}
	id, err := f.app.AuthenticateAgent(t.Context(), f.token, f.app.MCPDoors())
	if err != nil {
		t.Fatal(err)
	}
	board, err := f.app.AgentReports(t.Context(), id, day, "", "")
	rows := board.GamesByDay[day]
	if err != nil || len(rows) != 1 || len(rows[0].Reports) != 1 || rows[0].Reports[0].Status != "blocked" {
		t.Fatal("expected one stored blocked report", err)
	}
}
