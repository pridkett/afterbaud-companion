package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func await[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case v := <-events:
		return v
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for fixture")
	}
	panic("unreachable")
}

func TestService(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "board-secret")
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan int32, 10)
	canceled := make(chan int32, 10)
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "Where is the lantern?") || strings.Contains(string(body), "secret-") || strings.Contains(string(body), "board-secret") || r.Header.Get("Authorization") != "" {
			t.Error("wrong model input or credential")
		}
		n := calls.Add(1)
		started <- n
		if n != 3 && n != 4 {
			select {
			case <-r.Context().Done():
				canceled <- n
			case <-ctx.Done():
			}
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"East."}}]}`)
	}))
	defer model.Close()
	path := filepath.Join(t.TempDir(), "models.json")
	config := `{"tasks":{"hints":"local"},"profiles":{"local":{"endpoint":"` + model.URL + `","model":"local","context_bytes":2048,"max_tokens":40,"call_budget":4,"timeout":"20s"}}}`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}

	type obj = map[string]any
	registered := make(chan int32, 10)
	thinking := make(chan string, 20)
	left := make(chan string, 10)
	replied := make(chan string, 10)
	var instances atomic.Int32
	games := []link.Game{{ID: "pit", Prefix: "game_", Rights: []string{"read"}}}
	server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, nil)
	tool := func(name string, f func(obj) obj) {
		spec := &mcp.Tool{Name: name}
		if fields, ok := bridgeInputs[name]; ok {
			spec.InputSchema = inputs(fields)
		}
		mcp.AddTool(server, spec, func(_ context.Context, _ *mcp.CallToolRequest, in obj) (*mcp.CallToolResult, obj, error) {
			out := f(in)
			if out == nil {
				return &mcp.CallToolResult{IsError: true}, nil, nil
			}
			return nil, out, nil
		})
	}
	tool("afterbaud_get_permissions", func(obj) obj { return obj{"board_id": "board", "account_id": "user", "games": games} })
	tool("afterbaud_list_games", func(obj) obj { return obj{"games": games} })
	tool("game_close_console", func(obj) obj { t.Error("service tried to release a player console"); return obj{} })
	update := func(id, cursor string) obj {
		return obj{"version": 1, "instance_id": id, "lease": "secret-" + id, "games": []string{"pit"}, "renew_seconds": 1, "expires_seconds": 4, "cursor": cursor, "events": []obj{}}
	}
	tool("afterbaud_companion_register", func(in obj) obj {
		if in["name"] != "Laptop" || fmt.Sprint(in["games"]) != "[pit]" {
			t.Error("bad registration")
		}
		n := instances.Add(1)
		registered <- n
		return update(fmt.Sprint(n), "0")
	})
	check := func(in obj) string {
		id := fmt.Sprint(in["instance_id"])
		if id != fmt.Sprint(instances.Load()) || in["lease"] != "secret-"+id || fmt.Sprint(in["version"]) != "1" {
			t.Error("foreign or stale lease")
		}
		return id
	}
	var rejected atomic.Bool
	tool("afterbaud_companion_sync", func(in obj) obj {
		id := check(in)
		cursor, question := "1", "q"+id
		if id == "3" && rejected.Load() {
			cursor, question = "3", "replacement"
		}
		result := update(id, cursor)
		if in["cursor"] == "0" || (cursor == "3" && in["cursor"] == "1") {
			if in["status"] != "available" {
				t.Error("wrong initial status")
			}
			result["events"] = []obj{{"kind": "question", "cursor": cursor, "mode": "tips", "question_id": question, "text": "Where is the lantern?", "game": "pit", "invite": "invite-" + id, "generation": 2, "ttl_seconds": 30, "context": obj{"transcript": "secret-chat", "objects": []obj{{"name": "secret-object"}}}}}
			// A second terminal asks during the same poll and then
			// withdraws before the first request finishes. Only the first
			// cursor can be acknowledged or sent to the model.
			if id == "3" && in["cursor"] == "0" {
				result["cursor"] = "2"
				result["events"] = append(result["events"].([]obj), obj{"kind": "question", "cursor": "2", "mode": "tips", "question_id": "withdrawn", "text": "secret-withdrawn", "game": "pit", "invite": "second", "generation": 1, "ttl_seconds": 30})
			}
		} else if id == "3" && in["status"] == "away" {
			if len(left) != 0 {
				t.Error("the final tip was discarded before the game could poll")
			}
		} else {
			if in["cursor"] != cursor || in["status"] != "thinking" {
				t.Error("missing cursor acknowledgement or thinking heartbeat")
			}
			thinking <- id
		}
		return result
	})
	tool("afterbaud_companion_leave", func(in obj) obj { left <- check(in); return obj{"status": "expired"} })
	tool("afterbaud_companion_reply", func(in obj) obj {
		id := check(in)
		// A replacement arrived between the last sync and delivery.
		if id == "3" && in["question_id"] == "q3" && !rejected.Swap(true) {
			return nil
		}
		if id != "3" || in["question_id"] != "replacement" || in["invite"] != "invite-3" || fmt.Sprint(in["generation"]) != "2" || in["reply_id"] == "" || in["text"] != "East." {
			t.Error("stale or incorrect reply")
		}
		replied <- id
		return obj{"version": 1, "question_id": in["question_id"], "reply_id": in["reply_id"], "receipt": "r"}
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	var offline atomic.Bool
	var retryUntil atomic.Int64
	var dropped atomic.Bool
	board := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer board-secret" {
			t.Error("bad board credential")
		}
		if !dropped.Swap(true) {
			panic(http.ErrAbortHandler)
		}
		if offline.Swap(false) {
			retryUntil.Store(time.Now().Add(2 * time.Second).UnixNano())
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(529)
			return
		}
		if time.Now().UnixNano() < retryUntil.Load() {
			t.Error("ignored Retry-After")
		}
		handler.ServeHTTP(w, r)
	}))
	defer board.Close()
	defer cancel()
	if err := profile.Create("home", profile.Profile{Endpoint: board.URL, KeyRef: "env:AFTERBAUD_MCP_TOKEN", BoardID: "board", AccountID: "user", Games: []string{"pit"}}); err != nil {
		t.Fatal(err)
	}
	launch := []string{"run", "-profile", "home", "-name", "Laptop", "-models", path}
	done := make(chan error, 1)
	start := func() { go func() { done <- run(ctx, launch) }() }
	command := func(verb string) {
		t.Helper()
		if err := run(ctx, []string{verb, "-profile", "home"}); err != nil {
			t.Fatal(err)
		}
	}
	state := func(want string) {
		t.Helper()
		for until := time.Now().Add(time.Second); time.Now().Before(until); {
			if s, e := service.Control(ctx, "home", "status"); e == nil && s == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("expected %s", want)
	}
	start()
	if await(t, registered) != 1 {
		t.Fatal("wrong instance")
	}
	if err := run(ctx, launch); err == nil || !strings.Contains(err.Error(), "controller") {
		t.Fatal("duplicate owner", err)
	}
	if err := run(ctx, []string{"listen", "-profile", "home", "-models", path}); err == nil || !strings.Contains(err.Error(), "controller") {
		t.Fatal("simultaneous legacy listener", err)
	}
	command("status")
	if await(t, started) != 1 || await(t, thinking) != "1" || await(t, thinking) != "1" {
		t.Fatal("no sync during inference")
	}
	state("thinking")
	command("pause")
	if await(t, canceled) != 1 || await(t, left) != "1" {
		t.Fatal("pause did not cancel work")
	}
	state("paused")
	command("resume")
	if await(t, registered) != 2 || await(t, started) != 2 {
		t.Fatal("expected new invitation")
	}
	offline.Store(true)
	if await(t, canceled) != 2 || await(t, registered) != 3 {
		t.Fatal("disconnect reused stale work")
	}
	if await(t, started) != 3 || await(t, started) != 4 || await(t, replied) != "3" {
		t.Fatal("missing final answer")
	}
	state("away (budget exhausted)")
	command("stop")
	if err := await(t, done); err != nil || await(t, left) != "3" {
		t.Fatal(err)
	}
	state("stopped")
	start()
	if await(t, registered) != 4 || await(t, started) != 5 {
		t.Fatal("restart reused stale work")
	}
	command("stop")
	if await(t, canceled) != 5 || await(t, left) != "4" || await(t, done) != nil {
		t.Fatal("stop did not clean up")
	}
}

func TestServiceRequiresCompanionTools(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "first-key")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_URL", "http://127.0.0.1:1")
	t.Setenv("COMPANION_MODEL", "local")
	if err := profile.Create("default", profile.Profile{Endpoint: boardFixture(t, "north").url, KeyRef: "env:AFTERBAUD_MCP_TOKEN", BoardID: "north", AccountID: "player", Games: []string{"exultimate"}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := run(ctx, []string{"run"}); err == nil || !strings.Contains(err.Error(), "listen explicitly") {
		t.Fatal(err)
	}
}

// Drive the actual helper lease, including reply receipts, for questions
// submitted through the catalog. A direct lookup must never hit the model.
func TestCatalogPlayerReplies(t *testing.T) {
	type obj = map[string]any
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AFTERBAUD_MCP_TOKEN", "board-secret")
	t.Setenv("COMPANION_MODEL", "fixture")
	t.Setenv("COMPANION_MODELS", "")
	t.Setenv("COMPANION_MODEL_KEY", "")
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "Which ship?") {
			if strings.Contains(string(raw), "161081") || !strings.Contains(string(raw), "Kitty Planets strategy") {
				t.Error("wrong game scope")
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"Check the scout."}}]}`)
			return
		}
		if !strings.Contains(string(raw), "161081") || !strings.Contains(string(raw), "Barren Realms Elite") {
			t.Error("missing strategy stats")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"Keep a reserve."}}]}`)
	}))
	defer provider.Close()
	t.Setenv("COMPANION_MODEL_URL", provider.URL)
	games := []link.Game{{ID: "bre-native", Prefix: "bre_", Rights: []string{"read"}}, {ID: "lord-native", Prefix: "lord_", Rights: []string{"read"}}, {ID: "kitty-planets", Prefix: "planets_", Rights: []string{"read", "write"}}}
	server := mcp.NewServer(&mcp.Implementation{Name: "board", Version: "1"}, nil)
	replies := make(chan string, 5)
	planet := make(chan string, 2)
	var single atomic.Bool
	for _, name := range []string{"planets_look", "planets_wait", "planets_advise", "afterbaud_get_permissions", "afterbaud_list_games", "bre_companion_stats", "lord_companion_stats", "afterbaud_companion_register", "afterbaud_companion_sync", "afterbaud_companion_leave", "afterbaud_companion_reply"} {
		spec := &mcp.Tool{Name: name}
		if fields, ok := map[string]string{"planets_look": "", "planets_wait": "since events?:array timeout_ms?:integer", "planets_advise": "action_id expected_revision text"}[name]; ok {
			spec.InputSchema = inputs(fields)
		}
		if fields, ok := bridgeInputs[name]; ok {
			spec.InputSchema = inputs(fields)
		}
		mcp.AddTool(server, spec, func(_ context.Context, _ *mcp.CallToolRequest, in obj) (*mcp.CallToolResult, obj, error) {
			out := obj{"version": 1, "instance_id": "one", "lease": "private", "games": []string{"bre-native", "lord-native", "kitty-planets"}, "renew_seconds": 1, "expires_seconds": 5, "cursor": "0"}
			if single.Load() {
				out["games"] = []string{"bre-native"}
			}
			switch name {
			case "afterbaud_companion_register":
				if fmt.Sprint(in["games"]) != fmt.Sprint(out["games"]) {
					t.Error("unexpected helper scope", in["games"])
				}
			case "planets_look":
				if single.Load() {
					t.Error("polled unselected game")
				}
				out = obj{"panel": "Kitty Planets", "control": "tips", "question": "Which ship?", "revision": "rev"}
			case "planets_advise":
				if in["expected_revision"] != "rev" {
					t.Error("missing pending revision")
				}
				planet <- fmt.Sprint(in["text"])
				out = obj{"action_id": in["action_id"], "result": "advised"}
			case "afterbaud_get_permissions", "afterbaud_list_games":
				out = obj{"board_id": "board", "account_id": "user", "games": games}
			case "bre_companion_stats":
				out = obj{"gold": 161081, "bank": 0}
			case "lord_companion_stats":
				out = obj{"xp": 765}
			case "afterbaud_companion_sync":
				out["cursor"] = in["cursor"]
				if in["status"] == "available" {
					var game, text, id string
					switch in["cursor"] {
					case "0":
						game, text, id = "bre-native", "how much money do I have?", "1"
					case "1":
						game, text, id = "lord-native", "how many XP do I have?", "2"
					case "2":
						game, text, id = "bre-native", "What should I buy?", "3"
					}
					if id != "" {
						out["cursor"] = id
						out["events"] = []obj{{"kind": "question", "cursor": id, "mode": "tips", "question_id": id, "text": text, "game": game, "invite": "invite-" + id, "generation": 1, "ttl_seconds": 30}}
					}
				}
			case "afterbaud_companion_reply":
				replies <- fmt.Sprint(in["text"])
				out = obj{"version": 1, "reply_id": in["reply_id"], "question_id": in["question_id"], "receipt": "r"}
			}
			return nil, out, nil
		})
	}
	board := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer board.Close()
	if err := profile.Create("home", profile.Profile{Endpoint: board.URL, KeyRef: "env:AFTERBAUD_MCP_TOKEN", BoardID: "board", AccountID: "user", Games: []string{"bre-native", "lord-native", "kitty-planets"}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"run", "-profile", "home"}) }()
	for _, want := range []string{"161081 on hand", "765", "Keep a reserve."} {
		got := await(t, replies)
		if !strings.Contains(got, want) {
			t.Fatalf("want %s, got %s", want, got)
		}
	}
	if got := await(t, planet); got != "Check the scout." {
		t.Fatal(got)
	}
	cancel()
	await(t, done)
	single.Store(true)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { done <- run(ctx, []string{"run", "--game", "bre-native"}) }()
	if got := await(t, replies); !strings.Contains(got, "161081 on hand") {
		t.Fatal(got)
	}
	stop()
	await(t, done)
	if calls.Load() != 2 {
		t.Fatal("unexpected model calls", calls.Load())
	}
}
