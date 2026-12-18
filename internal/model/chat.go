package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"afterbaud-companion/internal/profile"
)

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func printable(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) || r == utf8.RuneError }) < 0
}

// WithBoardKey shares budgets with the original router while refusing to
// send a model credential that duplicates this board's active key.
func (r *Router) WithBoardKey(usesKey func(string) bool) *Router {
	bound := *r
	bound.usesBoardKey = usesKey
	return &bound
}

func (r *Router) complete(ctx context.Context, task Task, instructions string, input any) (string, error) {
	p := r.routes[task]
	if p == nil {
		return "", errors.New("no profile configured for this model task")
	}
	if r.Remaining(task) == 0 {
		return "", ErrBudget
	}
	body, err := p.request(task, instructions, input)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("invalid model request")
	}
	req.Header.Set("Content-Type", "application/json")
	if p.API == "messages" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	var key string
	if p.KeyRef != "" {
		key, err = profile.EndpointSecret(ctx, p.KeyRef, p.Endpoint)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(key) != key || key == os.Getenv("AFTERBAUD_MCP_TOKEN") || (r.usesBoardKey != nil && r.usesBoardKey(key)) {
			return "", errors.New("use a separate model credential")
		}
		if p.API == "messages" {
			req.Header.Set("x-api-key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := p.reserve(); err != nil {
		return "", err
	}
	client := &http.Client{Transport: r.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("model request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return "", ErrRateLimit
	}
	if res.StatusCode != http.StatusOK {
		return "", errors.New("model endpoint declined request")
	}
	const maxBody = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || len(raw) > maxBody || !utf8.Valid(raw) {
		return "", ErrReply
	}
	text, usage, err := p.parse(task, raw)
	if usage.Input != nil && *usage.Input < 0 || usage.Output != nil && (*usage.Output < 0 || *usage.Output > p.MaxTokens) {
		return "", ErrReply
	}
	if r.observe != nil {
		r.observe(usage)
	}
	text = strings.TrimSpace(text)
	if err != nil || text == "" || strings.HasPrefix(text, "/") || !printable(text) || (key != "" && strings.Contains(text, key)) {
		return "", ErrReply
	}
	return text, nil
}

func present(raw json.RawMessage) bool {
	return raw != nil && string(raw) != "null"
}
