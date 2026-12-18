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

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type testCaller struct{ http.RoundTripper }

func (c testCaller) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	const caller = `{"board_id":"board","player_id":12,"world":"tw","grant":"test","play":true}`
	req.Header.Set("X-Doorgames-Caller", base64.RawURLEncoding.EncodeToString([]byte(caller)))
	return c.RoundTripper.RoundTrip(req)
}

type tradeWorker struct {
	*fixture
	client   *mcp.ClientSession
	schemas  map[string]json.RawMessage
	dropped  string
	replayed bool
}

func (b *tradeWorker) GameSchema(game, tool string) json.RawMessage { return b.schemas[tool] }
func (b *tradeWorker) call(ctx context.Context, tool string, args json.RawMessage, out any) error {
	reply, err := b.client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err
	}
	if reply.IsError {
		b.t.Log(tool, reply.Content)
		return link.ErrDeclined
	}
	raw, err := json.Marshal(reply.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func (b *tradeWorker) ConsoleCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	err := b.call(ctx, tool, args, out)
	if err == nil {
		f := out.(*console.Frame)
		b.t.Log(tool, f.Prompt)
		b.seat = !f.Done
	}
	return err
}
func (b *tradeWorker) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	if b.seat {
		b.t.Fatal("structured call with console open")
	}
	if err := b.call(ctx, tool, args, out); err != nil {
		return err
	}
	if tool == "trade_at_port" && !b.replayed {
		if b.dropped == "" {
			b.dropped = string(args)
			return errors.New("lost receipt")
		}
		if string(args) != b.dropped {
			b.t.Fatal("changed replay")
		}
		b.replayed = true
	}
	return nil
}

// Exercise the compiled game over its private Unix socket. Only board
// identity, grants, presence and the sanitized checkout use the fixture.
func TestTradeWarsWorker(t *testing.T) {
	bin := os.Getenv("TRADEWARS_BIN")
	if bin == "" {
		t.Skip("set TRADEWARS_BIN to the compiled native door")
	}
	base, p, o := seed(t)
	dir, err := os.MkdirTemp("/tmp", "trade-worker-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "sock")
	if data, err := exec.Command(bin, "-d", dir, "--reference-map", "bigbang").CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	cmd := exec.Command(bin, "-d", dir, "--mcp-world", "tw", "--mcp-socket", socket, "mcp")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: &http.Client{Transport: testCaller{transport}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	b := &tradeWorker{fixture: base, client: session, schemas: map[string]json.RawMessage{}}
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		b.schemas[tool.Name], _ = json.Marshal(tool.InputSchema)
	}
	o.Create, o.Heal, o.Game = true, false, "tradewars-go"
	p.Games = []string{o.Game}
	o.Trade = TradeOptions{Enabled: true, Ship: "Pioneer", To: 124, SellAt: 866, Quantity: 5, Commodity: 1, Cash: 100, MinPrice: 1, MaxPrice: 30}
	if !TradeWarsSupported(b, o.Game) {
		t.Fatal("real worker failed capability check")
	}
	r, err := Play(t.Context(), b, p, o, nil)
	t.Log(r)
	if err != nil || !b.replayed || !strings.Contains(r.Recap, "sell 5") || r.Console.Turns == nil || *r.Console.Turns != 239 || b.seat || len(b.reports) != 1 {
		t.Fatal("route incomplete", err)
	}
}
