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
	"strings"
	"testing"
	"time"

	"afterbaud-companion/internal/link"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type planetsCaller struct{ http.RoundTripper }

func (c planetsCaller) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	const caller = `{"board_id":"board","player_id":42,"alias":"Pilot","world":"kitty-planets","grant":"test","play":true}`
	req.Header.Set("X-Doorgames-Caller", base64.RawURLEncoding.EncodeToString([]byte(caller)))
	return c.RoundTripper.RoundTrip(req)
}

type planetsWorker struct {
	*fixture
	client           *mcp.ClientSession
	schemas          map[string]json.RawMessage
	request, receipt string
	attempts         int
}

func (b *planetsWorker) GameSchema(_, tool string) json.RawMessage { return b.schemas[tool] }
func (b *planetsWorker) call(ctx context.Context, tool string, args json.RawMessage, out any) error {
	reply, err := b.client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err
	}
	if reply.IsError {
		return link.ErrDeclined
	}
	raw, err := json.Marshal(reply.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (b *planetsWorker) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	if game != planetsID || tool != "report" && tool != "draft_hold" {
		b.t.Fatal("unexpected player tool", game, tool)
	}
	if err := b.call(ctx, tool, args, out); err != nil {
		return err
	}
	if tool == "draft_hold" {
		b.attempts++
		reply := string(*out.(*json.RawMessage))
		if b.attempts == 1 {
			b.request, b.receipt = string(args), reply
			return errors.New("lost hold receipt")
		}
		if b.request != string(args) || b.receipt != reply {
			b.t.Fatal("replay changed request or receipt")
		}
	}
	return nil
}

// Start an isolated private worker. Only the fixture may join a new captain.
func TestPlanetsWorker(t *testing.T) {
	bin := os.Getenv("KITTY_PLANETS_BIN")
	if bin == "" {
		t.Skip("set KITTY_PLANETS_BIN to a local Kitty Planets executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "planets-worker-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "sock")
	cmd := exec.CommandContext(ctx, bin, "mcp", "--dir", dir, "--mcp-world", planetsID, "--mcp-socket", socket)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	for ctx.Err() == nil {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer tr.CloseIdleConnections()
	client := mcp.NewClient(&mcp.Implementation{Name: "companion-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: &http.Client{Transport: planetsCaller{tr}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	base, p, o := seed(t)
	b := &planetsWorker{fixture: base, client: session, schemas: map[string]json.RawMessage{}}
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(tool.Name, "operator_") || strings.HasPrefix(tool.Name, "admin_") {
			t.Fatal("operator tool exposed", tool.Name)
		}
		b.schemas[tool.Name], err = json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range strings.Fields("report rules routes preview order draft_hold look wait advise") {
		if len(b.schemas[name]) == 0 {
			t.Fatal("missing player capability", name)
		}
	}
	if !planetsSupported(b, planetsID) {
		t.Fatal("unsupported", string(b.schemas["report"]), string(b.schemas["draft_hold"]))
	}
	o.Game, o.Character, o.Heal, o.HoldShip = planetsID, "Pilot", false, 1
	p.Games = []string{o.Game}
	if _, err = Play(ctx, b, p, o, nil); err == nil || b.attempts != 0 {
		t.Fatal("played without an existing captain")
	}
	var view captainReport
	if err = b.call(ctx, "order", json.RawMessage(`{"expected_revision":"1-1-0-0","order":{"kind":"join"}}`), &view); err != nil || view.captain() != "Pilot" {
		t.Fatalf("seed captain %+v %v", view, err)
	}
	r, err := Play(ctx, b, p, o, nil)
	t.Log(r)
	if err != nil || b.attempts != 2 || r.Report != "checkout verified" || !r.Console.Closed || r.Console.Pending || r.Console.Steps != 1 || r.Console.Turns != nil || r.Calls != 0 {
		t.Fatal("unverified hold", err)
	}
	view = captainReport{}
	if err = b.call(ctx, "report", json.RawMessage(`{}`), &view); err != nil || view.Revision != "1-1-1-1" || view.captain() != "Pilot" || *view.Scores[0].Ready {
		t.Fatal("unexpected host or submission", err)
	}
	var orders []holdOrder
	if json.Unmarshal(view.Orders, &orders) != nil || len(orders) != 1 || orders[0] != (holdOrder{"hold", 1}) {
		t.Fatal("unexpected draft")
	}
	if _, err = Play(ctx, b, p, o, nil); err == nil || b.attempts != 2 {
		t.Fatal("attempted to replace a draft")
	}
}
