// Package link exposes a deliberately small set of Afterbaud operations.
// The model sees approved game reads without the board client or credentials.
package link

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/profile"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Game struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Prefix string   `json:"prefix"`
	Rights []string `json:"permissions"`
}

type Board struct {
	// One model conversation at a time on this helper connection.
	hintSlot           chan struct{}
	scheduled          bool
	session            *mcp.ClientSession
	games              []Game
	terminal           []terminalGame
	tools              map[string]bool
	readOnly           map[string]bool
	descriptions       map[string]string
	schemas            map[string]json.RawMessage
	boardID, accountID string
	selected           []string
	keyHash            [sha256.Size]byte
}

type bearer string

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func client(endpoint, key string) (*http.Client, error) {
	if err := profile.ValidateEndpoint(endpoint); err != nil {
		return nil, err
	}
	return &http.Client{Transport: bearer(key), Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func Connect(ctx context.Context, endpoint, key string) (*Board, error) {
	return connect(ctx, endpoint, key, nil, nil)
}

// ConnectProfile verifies identity before any game can be selected.
func ConnectProfile(ctx context.Context, p profile.Profile) (*Board, error) {
	return connectProfile(ctx, p, nil)
}

// ConnectNight requires explicit concurrency caps on every grant refresh.
// Retry-After stops further requests, including any uncertain retries.
func ConnectNight(ctx context.Context, p profile.Profile) (*Board, error) {
	b, err := connectProfile(ctx, p, &retryGate{})
	if err != nil {
		return nil, err
	}
	b.scheduled = true
	return b, nil
}

func connectProfile(ctx context.Context, p profile.Profile, retry *retryGate) (*Board, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	key, err := profile.EndpointSecret(ctx, p.KeyRef, p.Endpoint)
	if err != nil {
		return nil, err
	}
	return connect(ctx, p.Endpoint, key, &p, retry)
}

func connect(ctx context.Context, endpoint, key string, p *profile.Profile, retry *retryGate) (*Board, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("set AFTERBAUD_MCP_TOKEN")
	}
	hc, err := client(endpoint, key)
	if err != nil {
		return nil, err
	}
	if retry != nil {
		transport := limitedTransport{RoundTripper: hc.Transport, gate: retry}
		if p != nil && p.BoardID != "" {
			transport.board = ledger.Digest([]byte(p.BoardID))
		}
		hc.Transport = transport
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "afterbaud-companion", Version: "0.1.0-preview"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, errors.New("MCP connection failed. Check URL and board key")
	}
	b := &Board{hintSlot: make(chan struct{}, 1), session: s, keyHash: sha256.Sum256([]byte(key)), tools: make(map[string]bool)}
	if err = b.discover(ctx, p, key); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}
func (b *Board) Close()                                { b.session.Close() }
func (b *Board) UsesKey(key string) bool               { return sha256.Sum256([]byte(key)) == b.keyHash }
func (b *Board) Identity() (boardID, accountID string) { return b.boardID, b.accountID }
func (b *Board) HasTool(name string) bool              { return b.tools[name] }

func (b *Board) Games() []Game {
	games := slices.Clone(b.games)
	for i := range games {
		games[i].Rights = slices.Clone(games[i].Rights)
	}
	return games
}

func (b *Board) Enabled(id string) bool {
	if strings.HasPrefix(id, "@") {
		return false
	}
	if b.selected != nil && !slices.Contains(b.selected, id) {
		return false
	}
	for _, g := range b.games {
		if g.ID == id {
			return slices.Contains(g.Rights, "read") || slices.Contains(g.Rights, "write")
		}
	}
	return false
}

var ErrIdentity = errors.New("board or account mismatch. Check your profile and player key")
var errDeclined = errors.New("board declined request. Check grants and in-game consent")
var ErrOperator = errors.New("SysOp or admin key refused. Use a dedicated player credential")

func (b *Board) discover(ctx context.Context, expected *profile.Profile, key string) error {
	p, err := b.permissions(ctx)
	if err != nil {
		return err
	}
	// Reflected credentials must never reach the saved identity or catalog.
	if strings.Contains(p.BoardID, key) || strings.Contains(p.AccountID, key) {
		return errors.New("unsafe board identity")
	}
	b.boardID, b.accountID = p.BoardID, p.AccountID
	if expected != nil {
		if expected.BoardID != p.BoardID || expected.AccountID != p.AccountID {
			return ErrIdentity
		}
		b.selected = slices.Clone(expected.Games)
	}
	var list struct {
		Games    []Game         `json:"games"`
		Terminal []terminalGame `json:"terminal_only"`
	}
	if err := b.call(ctx, "afterbaud_list_games", map[string]any{}, &list); err != nil {
		return err
	}
	// Only the permissions response can grant rights. A disappearing world
	// between these calls must not keep its previous authorization.
	seen := map[string]bool{}
	prefixes := map[string]bool{}
	for _, g := range list.Games {
		if seen[g.ID] || prefixes[g.Prefix] || g.ID == "" || g.Prefix == "" ||
			strings.Contains(g.ID, key) || strings.Contains(g.Prefix, key) {
			return errors.New("invalid installation catalog")
		}
		seen[g.ID] = true
		prefixes[g.Prefix] = true
		grant, ok := p.grants[g.ID]
		if ok && grant.Prefix != g.Prefix {
			return errors.New("installation prefix changed during discovery")
		}
		g.Rights = grant.Rights
		b.games = append(b.games, g)
	}
	// Terminal entries are display-only, including when a saved game has
	// lost its worker. Never attach permissions or a tool prefix.
	for _, item := range list.Terminal {
		if item.ID == "" || strings.HasPrefix(item.ID, "@") || seen[item.ID] || strings.Contains(item.ID, key) || strings.Contains(item.Name, key) {
			continue
		}
		seen[item.ID] = true
		b.terminal = append(b.terminal, item)
	}
	// The SDK iterator follows nextCursor until the last page.
	b.descriptions = make(map[string]string)
	b.readOnly = make(map[string]bool)
	b.schemas = make(map[string]json.RawMessage)
	for t, err := range b.session.Tools(ctx, nil) {
		if err != nil || t == nil {
			return errors.New("could not list authorized tools")
		}
		if b.tools[t.Name] {
			return errors.New("ambiguous tool catalog")
		}
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			return errors.New("invalid input schema")
		}
		b.schemas[t.Name] = schema
		b.tools[t.Name] = true
		if !strings.Contains(t.Description, key) && !strings.Contains(t.Name, key) {
			b.descriptions[t.Name] = t.Description
		}
		b.readOnly[t.Name] = t.Annotations != nil && t.Annotations.ReadOnlyHint
	}
	return nil
}
func (b *Board) call(ctx context.Context, name string, in, out any) error {
	result, err := b.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		return errors.New("board call failed or timed out")
	}
	if result.IsError {
		return errDeclined
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil || string(data) == "null" || json.Unmarshal(data, out) != nil {
		return errors.New("unexpected board result")
	}
	return nil
}
