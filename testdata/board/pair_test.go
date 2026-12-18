package transport

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pridkett/bbs-common/doorctx"
)

func (f *fixtureBoard) startHelper(t *testing.T, name, endpoint string) {
	t.Helper()
	cmd := f.companion(t, endpoint, "run", "-name", name)
	startProcess(t, cmd)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, h := range f.app.Companions(t.Context(), f.player, f.game.ID) {
			if h.Name == name && h.Status == "available" {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("missing helper", name)
}

func startProcess(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Errorf("%s failed to stop", cmd.Path)
		}
	})
}

// Send an actual socket request, with no test-only API to the event registry.
func exchange(t *testing.T, link *doorctx.CompanionLink, q doorctx.CompanionRequest) doorctx.CompanionResponse {
	t.Helper()
	conn, e := net.DialTimeout("unix", link.Socket, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	q.Character, q.Token, q.Version = "Traveller", link.Token, 1
	var out doorctx.CompanionResponse
	if json.NewEncoder(conn).Encode(q) != nil || json.NewDecoder(conn).Decode(&out) != nil || out.Version != 1 {
		t.Fatal("launch exchange failed")
	}
	return out
}

func TestPrivatePairing(t *testing.T) {
	f := newFixture(t, "thepit")
	f.setup(t)
	var calls, unexpected atomic.Int64
	first := make(chan struct{})
	release := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkModelRequest(t, r, f.token, f.game.ID)
		switch calls.Add(1) {
		case 1:
			close(first)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Second):
				return
			}
		case 3:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Check the arena."}}]}`)
	}))
	t.Cleanup(model.Close)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { unexpected.Add(1); http.Error(w, "wrong helper", 500) }))
	t.Cleanup(other.Close)
	f.startHelper(t, "North", model.URL)
	second := fixtureBoard{app: f.app, game: f.game, player: f.player, boardID: f.boardID, origin: f.origin, token: f.token}
	second.home = t.TempDir()
	second.setup(t)
	second.startHelper(t, "South", other.URL)
	launch, err := os.ReadFile(f.launch(t, false))
	var c doorctx.Context
	if err != nil || json.Unmarshal(launch, &c) != nil || c.Companion == nil {
		t.Fatal("invalid terminal context")
	}
	call := func(q doorctx.CompanionRequest) doorctx.CompanionResponse { return exchange(t, c.Companion, q) }
	list := call(doorctx.CompanionRequest{Op: "list"})
	if len(list.Helpers) != 2 {
		t.Fatal("expected two helpers")
	}
	var instance string
	for _, h := range list.Helpers {
		if h.Name == "North" {
			instance = h.InstanceID
		}
	}
	if call(doorctx.CompanionRequest{Op: "ask", Text: "draft-secret"}).Error == "" {
		t.Fatal("accepted before consent")
	}
	time.Sleep(2300 * time.Millisecond)
	if calls.Load() != 0 || unexpected.Load() != 0 {
		t.Fatal("idle inference")
	}
	inv := call(doorctx.CompanionRequest{Op: "invite", InstanceID: instance}).Invite
	if inv == "" {
		t.Fatal("invite rejected")
	}
	ask := func() string {
		r := call(doorctx.CompanionRequest{Op: "ask", Invite: inv, Text: "Where now?", Context: &doorctx.CompanionScene{Panel: "town"}})
		if r.QuestionID == "" {
			t.Fatal("ask rejected")
		}
		return r.QuestionID
	}
	poll := func(id string) doorctx.CompanionResponse {
		return call(doorctx.CompanionRequest{Op: "poll", Invite: inv, QuestionID: id})
	}
	old := ask()
	select {
	case <-first:
	case <-time.After(8 * time.Second):
		t.Fatal("no inference")
	}
	start := time.Now()
	req, in, out := f.requests.Load(), f.inBytes.Load(), f.outBytes.Load()
	id := ask()
	close(release)
	if old == id || poll(old).Error == "" {
		t.Fatal("reused question")
	}
	check := func(id, want string) {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			r := poll(id)
			if r.Error != "" {
				t.Fatal("lost question")
			}
			if r.Answer != "" {
				if !strings.Contains(r.Answer, want) || r.Invite != inv || r.QuestionID != id {
					t.Fatal("wrong private answer")
				}
				return
			}
			time.Sleep(60 * time.Millisecond)
		}
		t.Fatal("answer timeout")
	}
	check(id, "Check the arena.")
	t.Logf("replacement question took %s, %d MCP requests, %d bytes up / %d down across both listeners", time.Since(start).Round(time.Millisecond), f.requests.Load()-req, f.inBytes.Load()-in, f.outBytes.Load()-out)
	check(ask(), "Model request failed")
	if calls.Load() != 3 || unexpected.Load() != 0 || f.replies.Load() != 2 {
		t.Fatalf("calls %d foreign %d accepted %d", calls.Load(), unexpected.Load(), f.replies.Load())
	}
	if call(doorctx.CompanionRequest{Op: "leave", Invite: inv}).Error != "" || poll(id).Error == "" {
		t.Fatal("leave failed")
	}
}

func checkModelRequest(t *testing.T, r *http.Request, token, game string) {
	t.Helper()
	content := modelPayload(t, r, token, game)
	var scene struct {
		Question, Panel string
		Objects         []struct {
			Name, Action string
			East, South  int
		}
	}
	dec := json.NewDecoder(strings.NewReader(content))
	dec.DisallowUnknownFields()
	if dec.Decode(&scene) != nil || dec.Decode(new(any)) != io.EOF ||
		scene.Question != "Where now?" || scene.Panel == "" || len(scene.Objects) > 16 {
		t.Error("expected a submitted question and visible scene only")
	}
}

func checkTaskRequest(t *testing.T, r *http.Request, token string) {
	t.Helper()
	var obj struct {
		Name, Action string
		East, South  int
	}
	dec := json.NewDecoder(strings.NewReader(modelPayload(t, r, token, "")))
	dec.DisallowUnknownFields()
	if dec.Decode(&obj) != nil || dec.Decode(new(any)) != io.EOF || obj.Name == "" {
		t.Error("expected one visible object")
	}
}

func modelPayload(t *testing.T, r *http.Request, token, game string) string {
	t.Helper()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32769))
	s := string(raw)
	// Both the chat envelope and the submitted scene are allowlisted.
	// A multimodal message, embedded screenshot or extra field fails.
	var chat struct {
		Model     string
		MaxTokens int `json:"max_tokens"`
		Messages  []struct{ Role, Content string }
		Parallel  *bool `json:"parallel_tool_calls"`
		Tools     []struct {
			Type     string
			Function struct {
				Name, Description string
				Parameters        json.RawMessage
			}
		}
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	if err != nil || len(raw) > 32768 || !json.Valid(raw) || dec.Decode(&chat) != nil ||
		len(chat.Messages) != 2 || chat.Messages[1].Role != "user" ||
		r.Header.Get("Authorization") != "" || strings.Contains(s, token) ||
		strings.Contains(s, "data:image") || strings.Contains(s, "draft-secret") {
		t.Error("model boundary violated")
		return ""
	}
	expected := map[string][]string{
		"thepit":     {"get_gladiator_status", "get_arena_loadout"},
		"usurper-go": {"get_adventurer_status", "get_adventurer_inventory"},
		"exultimate": {"get_avatar_status", "get_surroundings"},
	}[game]
	if len(chat.Tools) != len(expected) || (chat.Parallel != nil && *chat.Parallel) {
		t.Errorf("unexpected tool catalog for %s", game)
		return ""
	}
	for i, tool := range chat.Tools {
		f := tool.Function
		if tool.Type != "function" || f.Name != expected[i] || f.Description == "" || string(f.Parameters) != `{"type":"object","properties":{},"required":[],"additionalProperties":false}` {
			t.Error("unexpected tool definition")
		}
	}
	return chat.Messages[1].Content
}
