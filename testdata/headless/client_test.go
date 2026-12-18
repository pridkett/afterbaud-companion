package shift

import (
	"afterbaud-companion/internal/link"
	"context"
	"encoding/json"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"os"
	"strings"
	"testing"
)

type liveWorker struct {
	*fixture
	sess    *mcp.ClientSession
	schemas map[string]json.RawMessage
	dropped bool
	choices int
}

func (b *liveWorker) GameSchema(g, k string) json.RawMessage { return b.schemas[k] }
func (b *liveWorker) StructuredCall(ctx context.Context, g, k string, in json.RawMessage, out any) error {
	r, e := b.sess.CallTool(ctx, &mcp.CallToolParams{Name: k, Arguments: in})
	if e != nil {
		return e
	}
	if r.IsError {
		b.t.Logf("worker rejected %s", k)
		return link.ErrDeclined
	}
	if k == "join_fresh" {
		b.seat = true
		resp, e := http.Get(os.Getenv("CONTROL"))
		if e != nil {
			b.t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			b.t.Fatal(resp.Status)
		}
	}
	if k == "leave" {
		b.seat = false
	}
	if k == "choose" {
		b.choices++
		if !b.dropped {
			b.dropped = true
			return errors.New("injected loss after receipt")
		}
	}
	if k == "view" {
		b.t.Fatal("unexpected image request")
	}
	raw, e := json.Marshal(r.StructuredContent)
	if e != nil {
		return e
	}
	return json.Unmarshal(raw, out)
}
func TestExLive(t *testing.T) {
	base, p, o := seed(t)
	o.Heal = false
	p.Games = []string{"exultimate"}
	o.Game = p.Games[0]
	o.Create = true
	o.Turns = 32
	cli := mcp.NewClient(&mcp.Implementation{Name: "companion-test", Version: "1"}, nil)
	sess, e := cli.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: os.Getenv("WORKER") + "/mcp"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer sess.Close()
	tt, e := sess.ListTools(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	b := &liveWorker{fixture: base, sess: sess, schemas: map[string]json.RawMessage{}}
	for _, v := range tt.Tools {
		b.schemas[v.Name], _ = json.Marshal(v.InputSchema)
	}
	if !ExultimateSupported(b, o.Game) {
		t.Fatal("schema mismatch")
	}
	r, e := Play(t.Context(), b, p, o, nil)
	t.Log(o.Game, os.Getenv("CASE"), r.Status, r.Console.Steps, r.Report, b.choices)
	switch os.Getenv("CASE") {
	case "trinsic":
		if e != nil || !b.dropped || !strings.Contains(r.Recap, "dialogue choice") || r.Report != "checkout verified" || b.seat {
			t.Fatal("opening failed")
		}
	case "expired":
		if e == nil || r.Console.Closed || b.choices != 0 || len(b.reports) > 0 {
			t.Fatal("expiry failed")
		}
	default:
		if e == nil || b.seat || b.choices != 0 || len(b.reports) > 0 {
			t.Fatal("contention failed")
		}
	}
}
func (b *liveWorker) Presence(context.Context, string) (link.Seats, error) { return link.Seats{}, nil }
