// Package link exposes a deliberately small set of Afterbaud operations.
// The language model never receives an MCP client or a tool catalog.
package link

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Game struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Prefix string   `json:"prefix"`
	Rights []string `json:"permissions"`
}

type Board struct {
	session *mcp.ClientSession
	games   []Game
	tools   map[string]bool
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
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("provide an absolute endpoint without credentials, query or fragment")
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, errors.New("use HTTPS or local loopback HTTP")
	}
	return &http.Client{Transport: bearer(key), Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func Connect(ctx context.Context, endpoint, key string) (*Board, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("set AFTERBAUD_MCP_TOKEN")
	}
	hc, err := client(endpoint, key)
	if err != nil {
		return nil, err
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "afterbaud-companion", Version: "0.1.0-preview"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: hc, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return nil, errors.New("MCP connection failed. Check URL and board key")
	}
	b := &Board{session: s, tools: make(map[string]bool)}
	if err = b.discover(ctx); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}
func (b *Board) Close() { b.session.Close() }
func (b *Board) discover(ctx context.Context) error {
	var p struct {
		Games []Game `json:"games"`
	}
	if err := b.call(ctx, "afterbaud_get_permissions", map[string]any{}, &p); err != nil {
		return err
	}
	b.games = p.Games
	for t, err := range b.session.Tools(ctx, nil) {
		if err != nil {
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
		return errors.New("board declined request. Check grants and in-game consent")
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
		if len(features) == 0 {
			features = append(features, "discovery only")
		}
		rows = append(rows, fmt.Sprintf("%s  %s  %s  %s", g.ID, g.Prefix, strings.Join(g.Rights, ","), strings.Join(features, ", ")))
	}
	return rows
}

func (b *Board) advisor() (string, error) {
	for _, g := range b.games {
		if g.ID == "exultimate" && g.Prefix == "exultimate_" && slices.Contains(g.Rights, "write") && b.has(g, "look", "wait", "advise") {
			return g.Prefix, nil
		}
	}
	return "", errors.New("need Exultimate Player access with the look, wait and advise tools on /mcp")
}
