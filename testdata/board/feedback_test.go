package transport

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pridkett/afterbaud/internal/bbs"
	"github.com/pridkett/afterbaud/internal/store"
	"github.com/pridkett/afterbaud/internal/store/memory"
)

// Seed two matching checkouts. The admin client runs in a fresh
// directory without access to any saved player credentials.
func TestCompanionFeedback(t *testing.T) {
	ctx := t.Context()
	db := memory.New()
	root := t.TempDir()
	admin, err := db.CreateFirstOperator(ctx, store.Actor{Local: true}, "TestAdmin", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	issue := func(a store.Actor, grants store.DoorGrants) (string, store.AgentKey) {
		t.Helper()
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			t.Fatal(err)
		}
		token := fmt.Sprintf("rgm_%d.%s", a.UserID, base64.RawURLEncoding.EncodeToString(secret[:]))
		key := store.DoorCredential{World: store.MultiDoorWorld, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Name: "Disposable", AuthVersion: a.AuthVersion, Grants: grants, Expires: time.Now().Add(time.Hour)}
		if err := db.AddDoorCredential(ctx, a, key); err != nil {
			t.Fatal(err)
		}
		return token, store.AgentKey{Digest: key.Digest}
	}
	op, _ := issue(store.ActorFor(admin), store.DoorGrants{store.BoardWorld: {Admin: store.ReadAccess}})
	var player string
	for _, name := range []string{"FictionalOne", "FictionalTwo"} {
		u, err := db.CreateUser(ctx, name, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		a := store.ActorFor(u)
		token, key := issue(a, store.DoorGrants{"thepit": {Player: store.WriteAccess}})
		player = token
		if err := db.UpdateAgentGame(ctx, a, key, "thepit", &store.Checkout{Status: "blocked", Summary: "Could not open the game.", Feedback: "1. open_console, open console. Expected ready prompt. Observed unexpected prompt."}); err != nil {
			t.Fatal(err)
		}
	}
	app, err := bbs.New(db, bbs.Options{FileDirectory: filepath.Join(root, "files")})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	origin := "http://" + srv.Listener.Addr().String()
	handler, stop, err := StartDoorMCP(ctx, app, origin, root, true, DefaultMCPConcurrency)
	if err != nil || handler == nil {
		t.Fatal("missing disposable MCP handler", err)
	}
	defer stop()
	web, err := NewWeb(ctx, app, origin, WebOptions{DoorMCP: handler})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = web
	srv.Start()
	defer srv.Close()

	if player == op || !strings.Contains(srv.URL, "127.0.0.1") {
		t.Fatal("bad fixture")
	}
	home := t.TempDir()
	dir := filepath.Join(home, "reports")
	cli := func(key, action string) (string, error) {
		cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("FIXTURE_BIN"), "companion"), "feedback", action, "-root", dir)
		cmd.Env = []string{"HOME=" + home, "AFTERBAUD_SYSOP_URL=" + srv.URL + "/mcp", "AFTERBAUD_SYSOP_TOKEN=" + key}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), player) || strings.Contains(string(out), op) || strings.Contains(string(out), "Fictional") {
			t.Fatal("leaked private data")
		}
		return string(out), err
	}
	if _, err := cli(player, "fetch"); err == nil {
		t.Fatal("player read aggregate")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("player data")
	}
	out, err := cli(op, "fetch")
	if err != nil {
		t.Fatal(err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".activity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Today string
		Days  []struct {
			Games []struct{ Reports []struct{ Feedback string } }
		}
	}
	if json.Unmarshal(raw, &result) != nil || result.Today == "" || len(result.Days) == 0 {
		t.Fatal("empty batch")
	}
	games := result.Days[len(result.Days)-1].Games
	if len(games) != 2 {
		t.Fatal("games", len(games))
	}
	for _, game := range games {
		if len(game.Reports) != 1 || game.Reports[0].Feedback == "" {
			t.Fatal("missing checkout")
		}
	}
	t.Log(result.Today, len(result.Days), len(games), "players")
	for i := 0; i < 2; i++ {
		out, err = cli("", "build")
		if err != nil {
			t.Fatal(err, out)
		}
		files, err := filepath.Glob(filepath.Join(dir, "FEEDBACK_*.md"))
		if err != nil || len(files) != 1 {
			t.Fatal("expected just the active day")
		}
		md, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"feedback-meta:", "complete=false", "thepit"} {
			if !strings.Contains(strings.ToLower(string(md)), v) {
				t.Errorf("missing %s", v)
			}
		}
		if strings.Contains(string(md), op) || strings.Contains(string(md), player) {
			t.Fatal("private credential in digest")
		}
	}
	if script := os.Getenv("PENDING_DAYS"); script != "" {
		raw, err = exec.CommandContext(ctx, "python3", script, "--root", dir, "--today", result.Today).Output()
		var pending struct {
			FirstRun bool `json:"first_run"`
			Pull     []string
		}
		if err != nil || json.Unmarshal(raw, &pending) != nil || pending.FirstRun || len(pending.Pull) != 1 || pending.Pull[0] != result.Today {
			t.Fatal("pending-days check failed")
		}
		t.Log("pending-days recognized the partial day")
	}
}
