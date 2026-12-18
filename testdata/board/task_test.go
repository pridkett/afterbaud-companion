package transport

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pridkett/bbs-common/doorctx"
)

// A native launch supplies a single choice. Exercise the board registry,
// player MCP credential and running helper without a game-specific adapter.
func TestPrivatePairingTask(t *testing.T) {
	f := newFixture(t, "thepit")
	f.setup(t)
	task := doorctx.CompanionTask{Operation: "pickup", Handle: "one_use_handle_0001"}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		if !strings.Contains(body, "gold coin") || strings.Contains(body, task.Handle) || strings.Contains(body, f.token) {
			t.Error("unexpected model data")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"YES"}}]}`)
	}))
	t.Cleanup(model.Close)
	f.startHelper(t, "Guide", model.URL)
	link, finish, err := f.app.OpenCompanionBridge(t.Context(), f.player, f.game.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	call := func(q doorctx.CompanionRequest) doorctx.CompanionResponse { return exchange(t, link, q) }
	list := call(doorctx.CompanionRequest{Op: "list"})
	if len(list.Helpers) != 1 {
		t.Fatal("expected one helper")
	}
	inv := call(doorctx.CompanionRequest{Op: "invite", InstanceID: list.Helpers[0].InstanceID}).Invite
	for _, op := range []string{"ask", "task"} {
		req := doorctx.CompanionRequest{Op: op, Invite: inv, Text: "pickup", Context: &doorctx.CompanionScene{Panel: "world", Objects: []doorctx.CompanionObject{{Name: "gold coin"}}}}
		if op == "task" {
			req.Text = ""
			req.Task = &task
		}
		q := call(req)
		if q.Status != "pending" || q.QuestionID == "" {
			t.Fatal("request rejected", op)
		}
		deadline := time.Now().Add(10 * time.Second)
		for q.Status != "answered" && q.Error == "" && time.Now().Before(deadline) {
			time.Sleep(150 * time.Millisecond)
			q = call(doorctx.CompanionRequest{Op: "poll", Invite: inv, QuestionID: q.QuestionID})
		}
		if q.Status != "answered" {
			t.Fatal("missing answer", op)
		}
		if op == "ask" && (q.Answer != "YES" || q.Task != nil) {
			t.Fatal("ordinary answer gained authority")
		}
		if op == "task" && (q.Task == nil || *q.Task != task) {
			t.Fatal("task mismatch")
		}
	}
}
