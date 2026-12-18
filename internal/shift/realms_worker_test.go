package shift

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"afterbaud-companion/internal/link"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Use a fresh private worker, never the operator's board socket. The
// fixture implements the board's account, grant and checkout calls.
type realmsWorker struct {
	*fixture
	socket  string
	client  *mcp.ClientSession
	schemas map[string]json.RawMessage
	move    string
	opens   int
	closed  bool
}
type realmsTransport struct{ *http.Transport }

func (h realmsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("X-Doorgames-Caller", base64.RawURLEncoding.EncodeToString([]byte(`{"board_id":"board","player_id":42,"world":"the-realms","grant":"test","play":true}`)))
	return h.Transport.RoundTrip(req)
}

func (b *realmsWorker) connect(ctx context.Context) {
	b.t.Helper()
	tr := realmsTransport{&http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", b.socket)
	}}}
	b.t.Cleanup(tr.CloseIdleConnections)
	client := mcp.NewClient(&mcp.Implementation{Name: "companion-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://world/mcp", HTTPClient: &http.Client{Transport: tr}}, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { session.Close() })
	b.client = session
}

func (b *realmsWorker) GameSchema(_, tool string) json.RawMessage { return b.schemas[tool] }
func (b *realmsWorker) call(ctx context.Context, tool string, args, out any) error {
	r, err := b.client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err
	}
	if r.IsError {
		return link.ErrDeclined
	}
	data, err := json.Marshal(r.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
func (b *realmsWorker) StructuredCall(ctx context.Context, game, tool string, raw json.RawMessage, out any) error {
	b.t.Helper()
	if err := b.call(ctx, tool, raw, out); err != nil {
		b.t.Fatal(tool, err)
	}
	switch tool {
	case "start_session":
		b.opens++
		if b.call(ctx, "start_session", raw, new(any)) != link.ErrDeclined {
			b.t.Fatal("second controller accepted")
		}
	case "move_overland":
		if b.move == "" {
			b.move = string(raw)
			b.client.Close()
			b.connect(ctx)
			return errors.New("lost reply")
		}
		if b.move != string(raw) {
			b.t.Fatal("different move on reconnect")
		}
	case "end_session":
		b.closed = true
	}
	return nil
}

func TestRealmsWorker(t *testing.T) {
	path := os.Getenv("REALMS_TEST_BINARY")
	if path == "" {
		t.Skip("set REALMS_TEST_BINARY to the local therealms executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "realms-25-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	base, p, o := seed(t)
	b := &realmsWorker{fixture: base, socket: filepath.Join(dir, "w"), schemas: map[string]json.RawMessage{}}
	cmd := exec.CommandContext(ctx, path, "serve", "--db", filepath.Join(dir, "test.db"), "--world-id", "the-realms", "--socket", b.socket, "--world-seed", "143")
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Signal(os.Interrupt); cmd.Wait() }()
	for ctx.Err() == nil {
		conn, err := net.DialTimeout("unix", b.socket, time.Second)
		if err == nil {
			conn.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.connect(ctx)
	for tool, err := range b.client.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		b.schemas[tool.Name], err = json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !RealmsSupported(b, "the-realms") {
		t.Fatalf("unsupported %s %s", b.schemas["start_session"], b.schemas["move_overland"])
	}
	var ruler struct{ ID string }
	for _, name := range []string{"Keeper", "Scout"} {
		if err = b.call(ctx, "create_player", map[string]string{"request_id": name, "name": name}, &ruler); err != nil {
			t.Fatal(err)
		}
	}
	o.Game, o.Character, o.Heal = "the-realms", ruler.ID, false
	p.Games = []string{o.Game}
	r, err := Play(ctx, b, p, o, nil)
	t.Log(r)
	if err != nil || b.opens != 1 || !b.closed || b.move == "" || !r.Console.Closed || r.Console.Pending || r.Report != "checkout verified" || r.Console.Turns == nil || *r.Console.Turns != 94 {
		t.Fatal("single step and checkout", err)
	}
	var page struct{ Rulers []struct{ Occupied bool } }
	if err = b.call(ctx, "list_players", map[string]any{}, &page); err != nil || len(page.Rulers) != 2 || page.Rulers[0].Occupied || page.Rulers[1].Occupied {
		t.Fatal("ruler not released", err)
	}
}
