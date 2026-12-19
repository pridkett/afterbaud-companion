// Overlay this file into Afterbaud's internal/transport test package.
// Nothing here is linked into a board or a shipped companion binary.
package transport

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pridkett/afterbaud/internal/bbs"
	"github.com/pridkett/afterbaud/internal/door"
	"github.com/pridkett/afterbaud/internal/store"
	"github.com/pridkett/afterbaud/internal/store/memory"
	"github.com/pridkett/bbs-common/doorctx"
)

// The fixture issues a disposable player credential for the requested workers.
// Run the terminal and the companion separately. The door gets only the
// launch context and the companion gets only its own account's MCP key.
type fixtureBoard struct {
	app                                  *bbs.App
	observe                              func(*doorctx.CompanionLink) *doorctx.CompanionLink
	game                                 door.Definition
	games                                []door.Definition
	player                               int64
	boardID, origin, token, home         string
	requests, inBytes, outBytes, replies atomic.Int64
	reports                              atomic.Int64
	loseReport                           atomic.Bool
}

func newFixture(t *testing.T, game string, env ...string) *fixtureBoard {
	t.Helper()
	return newFixtureWithFilter(t, game, nil, env...)
}

func newFixtureWithFilter(t *testing.T, game string, filter func(http.Handler) http.Handler, env ...string) *fixtureBoard {
	t.Helper()
	return newFixtureGames(t, []string{game}, filter, env...)
}

func newFixtureGames(t *testing.T, games []string, filter func(http.Handler) http.Handler, env ...string) *fixtureBoard {
	t.Helper()
	game := games[0]
	ctx := t.Context()
	db := memory.New()
	u, err := db.CreateUser(ctx, "Traveller", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.StorageID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := os.Getenv("FIXTURE_BIN")
	if !filepath.IsAbs(bin) || filepath.Base(game) != game {
		t.Fatal("need absolute FIXTURE_BIN and a game name")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	token := fmt.Sprintf("rgm_%d.%s", u.ID, base64.RawURLEncoding.EncodeToString(secret[:]))
	key := store.DoorCredential{
		World: store.MultiDoorWorld, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(token))),
		Name: "Fixture", AuthVersion: u.AuthVersion,
		Grants: store.DoorGrants{game: {Player: store.WriteAccess}}, Expires: time.Now().Add(time.Hour),
	}
	for _, id := range games[1:] {
		if filepath.Base(id) != id {
			t.Fatal("invalid installation")
		}
		key.Grants[id] = key.Grants[game]
	}
	if err := db.AddDoorCredential(ctx, store.ActorFor(u), key); err != nil {
		t.Fatal(err)
	}
	d := door.Definition{
		ID: game, Name: game, Command: []string{filepath.Join(bin, game)},
		Directory: dir, World: dir, InlineContext: true, Encoding: "utf8", Capacity: 4, Access: "S10", MCP: true, Env: env,
	}
	doors := []door.Definition{d}
	for _, id := range games[1:] {
		other := d
		other.ID, other.Name, other.Command = id, id, []string{filepath.Join(bin, id)}
		other.Directory = t.TempDir()
		other.World = other.Directory
		doors = append(doors, other)
	}
	app, err := bbs.New(db, bbs.Options{FileDirectory: filepath.Join(dir, "files"), Doors: doors})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	origin := "http://" + srv.Listener.Addr().String()
	handler, stop, err := StartDoorMCP(ctx, app, origin, dir, true, DefaultMCPConcurrency)
	if err != nil || handler == nil {
		srv.Close()
		t.Fatal("cannot start disposable worker", err)
	}
	t.Cleanup(stop)
	web, err := NewWeb(ctx, app, origin, WebOptions{DoorMCP: handler})
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	f := &fixtureBoard{app: app, game: d, games: doors, player: u.ID, boardID: id, origin: origin, token: token, home: t.TempDir()}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if e != nil {
			w.WriteHeader(400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.requests.Add(1)
		f.inBytes.Add(int64(len(raw)))
		rec := httptest.NewRecorder()
		web.ServeHTTP(rec, r)
		f.outBytes.Add(int64(rec.Body.Len()))
		var q struct{ Params struct{ Name string } }
		var res struct{ Result *struct{ IsError bool } }
		if json.Unmarshal(raw, &q) == nil && q.Params.Name == "afterbaud_companion_reply" &&
			json.Unmarshal(rec.Body.Bytes(), &res) == nil && res.Result != nil && !res.Result.IsError {
			f.replies.Add(1)
		}
		if q.Params.Name == "afterbaud_report_game" {
			f.reports.Add(1)
			if f.loseReport.Swap(false) {
				// Discard the reply only after the real broker has run.
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
	if filter != nil {
		srv.Config.Handler = filter(srv.Config.Handler)
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return f
}

func (f *fixtureBoard) companion(t *testing.T, modelURL string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("FIXTURE_BIN"), "companion"), args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = f.home
	cmd.Env = []string{
		"HOME=" + f.home, "XDG_CONFIG_HOME=" + f.home, "TMPDIR=" + os.TempDir(),
		"AFTERBAUD_MCP_URL=" + f.origin + "/mcp", "AFTERBAUD_MCP_TOKEN=" + f.token,
	}
	if modelURL != "" {
		cmd.Env = append(cmd.Env, "COMPANION_MODEL=fixture", "COMPANION_MODEL_URL="+modelURL)
	}
	return cmd
}

func (f *fixtureBoard) setup(t *testing.T, more ...string) {
	t.Helper()
	// A worker can still be starting when the web broker accepts connections.
	if out, err := f.companion(t, "", "init", "-headless", "-games", strings.Join(append([]string{f.game.ID}, more...), ",")).CombinedOutput(); err != nil {
		t.Fatalf("setup failed: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		out, e := f.companion(t, "", "scan", "-profile", "default").CombinedOutput()
		if e == nil && bytes.Contains(out, []byte(f.game.ID)) && !bytes.Contains(out, []byte("worker unavailable")) && !bytes.Contains(out, []byte("missing grant")) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker discovery failed: %s", strings.ReplaceAll(string(out), f.token, "[redacted]"))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// launch supplies a path rather than putting the socket token in argv.
func (f *fixtureBoard) launch(t *testing.T, graphics bool) string {
	t.Helper()
	link, stop, err := f.app.OpenCompanionBridge(t.Context(), f.player, f.game.ID)
	if err != nil || link == nil {
		t.Fatal("launch failed", err)
	}
	t.Cleanup(stop)
	c := doorctx.Context{
		Version: 1, BoardID: f.boardID, InstallationID: f.game.ID, PlayerID: f.player,
		Node: 1, Alias: "Traveller", SecondsLeft: 600, KittyGraphics: graphics, Companion: link,
	}
	if f.observe != nil {
		c.Companion = f.observe(link)
	}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "launch.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
