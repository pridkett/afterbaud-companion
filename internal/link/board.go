// Package link exposes a deliberately small set of Afterbaud operations.
// The language model never receives an MCP client or a tool catalog.
package link

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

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
	session            *mcp.ClientSession
	games              []Game
	tools              map[string]bool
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
		hc.Transport = limitedTransport{hc.Transport, retry}
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "afterbaud-companion", Version: "0.1.0-preview"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, errors.New("MCP connection failed. Check URL and board key")
	}
	b := &Board{session: s, keyHash: sha256.Sum256([]byte(key)), tools: make(map[string]bool)}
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
	var p struct {
		BoardID   string `json:"board_id"`
		AccountID string `json:"account_id"`
		Games     []Game `json:"games"`
		Limits    struct {
			Advisory bool `json:"user_and_key_limits_advisory"`
		} `json:"limits"`
	}
	if err := b.call(ctx, "afterbaud_get_permissions", map[string]any{}, &p); err != nil {
		return err
	}
	if p.Limits.Advisory {
		return ErrOperator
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
	grants := map[string]Game{}
	for _, g := range p.Games {
		for _, right := range g.Rights {
			if right != "read" && right != "write" {
				return ErrOperator
			}
		}
		if _, found := grants[g.ID]; found {
			return errors.New("ambiguous game grants")
		}
		grants[g.ID] = g
	}
	var list struct {
		Games []Game `json:"games"`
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
		grant, ok := grants[g.ID]
		if ok && grant.Prefix != g.Prefix {
			return errors.New("installation prefix changed during discovery")
		}
		g.Rights = grant.Rights
		b.games = append(b.games, g)
	}
	// The SDK iterator follows nextCursor until the last page.
	for t, err := range b.session.Tools(ctx, nil) {
		if err != nil || t == nil {
			return errors.New("could not list authorized tools")
		}
		b.tools[t.Name] = true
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
func (b *Board) has(g Game, suffixes ...string) bool {
	if g.Prefix == "" {
		return false
	}
	for _, s := range suffixes {
		if !b.tools[g.Prefix+s] {
			return false
		}
	}
	return true
}

// Catalog is descriptive. Similar tool names never authorize actions.
func (b *Board) Catalog() []string {
	var rows []string
	for _, g := range b.games {
		var features []string
		if b.has(g, "look", "wait", "advise") {
			features = append(features, "advice tools")
		}
		if b.has(g, "open_console", "close_console") {
			features = append(features, "console")
		}
		if b.has(g, "get_scene") || b.has(g, "get_ship") {
			features = append(features, "structured")
		}
		available := false
		for name := range b.tools {
			if strings.HasPrefix(name, g.Prefix) {
				available = true
				break
			}
		}
		switch {
		case len(g.Rights) == 0:
			features = append(features, "missing grant")
		case !available:
			features = append(features, "worker unavailable or no advertised tools")
		case !supportsTips(g.ID):
			features = append(features, "unsupported game for tips")
		case !slices.Contains(g.Rights, "write"):
			features = append(features, "missing Player write grant")
		case !b.has(g, "look", "wait", "advise"):
			features = append(features, "tips unsupported by worker")
		}
		if b.selected != nil && !slices.Contains(b.selected, g.ID) {
			features = append(features, "disabled")
		}
		rows = append(rows, fmt.Sprintf("%s  %s  %s  %s", g.ID, g.Prefix, strings.Join(g.Rights, ","), strings.Join(features, ", ")))
	}
	for _, id := range b.selected {
		if !slices.ContainsFunc(b.games, func(g Game) bool { return g.ID == id }) {
			rows = append(rows, id+"  missing grant or installation removed")
		}
	}
	return rows
}

func supportsTips(id string) bool { return id == "exultimate" || id == "kitty-planets" }

func (b *Board) advisor(game string) (string, error) {
	if !supportsTips(game) {
		return "", errors.New("choose exultimate or kitty-planets")
	}
	for _, g := range b.games {
		if g.ID == game && b.Enabled(g.ID) && slices.Contains(g.Rights, "write") && b.has(g, "look", "wait", "advise") {
			return g.Prefix, nil
		}
	}
	return "", fmt.Errorf("need %s enabled with Player access and the look, wait and advise tools on /mcp", game)
}
