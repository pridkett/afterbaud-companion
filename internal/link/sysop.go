package link

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var ErrSysOpGrant = errors.New("use a dedicated key with only @board admin-read on the same board and account")

// SysOp has no game, write, inbox, profile or arbitrary tool methods.
// Each read verifies effective grants, including after transient failures.
// Use serially so the whole run observes the same Retry-After and identity.
type SysOp struct {
	http               *http.Client
	endpoint, key      string
	boardID, accountID string
	gate               retryGate
}

func NewSysOp(endpoint, key string) (*SysOp, error) {
	if endpoint == "" || key == "" || strings.TrimSpace(key) != key || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("set AFTERBAUD_SYSOP_URL and AFTERBAUD_SYSOP_TOKEN in a separate SysOp environment")
	}
	h, err := client(endpoint, key)
	if err != nil {
		return nil, err
	}
	s := &SysOp{http: h, endpoint: endpoint, key: key}
	h.Transport = limitedTransport{RoundTripper: h.Transport, gate: &s.gate}
	return s, nil
}

func (s *SysOp) BoardID() string { return s.boardID }

// Activity reads today with two empty arguments, one named date with
// just first, or an inclusive range with both dates. Never filter feedback.
func (s *SysOp) Activity(ctx context.Context, first, last string) (json.RawMessage, error) {
	args := map[string]string{}
	if last != "" {
		args["start_day"], args["end_day"] = first, last
	} else if first != "" {
		args["day"] = first
	}
	var err error
	for attempt := range 2 {
		delay := s.gate.delay()
		if attempt != 0 {
			delay = max(delay, 250*time.Millisecond)
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		var data json.RawMessage
		data, err = s.read(ctx, args)
		if err == nil || errors.Is(err, ErrSysOpGrant) || ctx.Err() != nil {
			return data, err
		}
		// A failed range falls back to the requested dates individually.
		if last != "" {
			break
		}
	}
	return nil, err
}

func (s *SysOp) read(ctx context.Context, args map[string]string) (json.RawMessage, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "afterbaud-companion-sysop", Version: "0.1.0-preview"}, nil)
	session, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: s.endpoint, HTTPClient: s.http, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, errors.New("SysOp connection failed. Check URL and key")
	}
	b := Board{session: session}
	defer b.Close()
	var p permissions
	if err := b.call(ctx, "afterbaud_get_permissions", map[string]any{}, &p); err != nil {
		return nil, err
	}
	if len(p.Games) != 1 || p.Games[0].ID != "@board" || !slices.Equal(p.Games[0].Rights, []string{"admin-read"}) ||
		strings.TrimSpace(p.BoardID) == "" || strings.TrimSpace(p.AccountID) == "" ||
		strings.Contains(p.BoardID, s.key) || strings.Contains(p.AccountID, s.key) ||
		s.boardID != "" && (s.boardID != p.BoardID || s.accountID != p.AccountID) {
		return nil, ErrSysOpGrant
	}
	s.boardID, s.accountID = p.BoardID, p.AccountID
	var data json.RawMessage
	if err := b.call(ctx, "afterbaud_get_agent_activity", args, &data); err != nil {
		return nil, err
	}
	if bytes.Contains(data, []byte(s.key)) {
		return nil, errors.New("unsafe activity result")
	}
	return data, nil
}
