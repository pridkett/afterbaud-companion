package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	return r.exchange(ctx, task, body, nil)
}

// exchange applies the same credential, budget, timeout and reply checks
// to every round. Only an active hint with offered tools may accept a call.
func (r *Router) exchange(ctx context.Context, task Task, body []byte, call *hintCall) (string, error) {
	p := r.routes[task]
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
		if r.synthetic {
			var transportErr *url.Error
			if errors.As(err, &transportErr) {
				err = transportErr.Err
			}
			return "", errors.New(cleanMessage(err.Error(), key))
		}
		return "", errors.New("model request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var detail string
		if r.synthetic {
			body, _ := io.ReadAll(io.LimitReader(res.Body, 16<<10))
			detail = providerMessage(body, key)
		}
		return "", statusError(res.StatusCode, detail)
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
	if err != nil && r.synthetic {
		var envelope struct{ Error json.RawMessage }
		if json.Unmarshal(raw, &envelope) == nil && present(envelope.Error) {
			if detail := providerMessage(envelope.Error, key); detail != "" {
				return "", fmt.Errorf("HTTP 200 with provider error — %s: %w", detail, ErrReply)
			}
		}
		return "", fmt.Errorf("HTTP 200 but the response did not match the %s API: %w", p.API, ErrReply)
	}
	if usage.Input != nil && *usage.Input < 0 || usage.Output != nil && (*usage.Output < 0 || *usage.Output > p.MaxTokens) {
		return "", ErrReply
	}
	if r.observe != nil {
		r.observe(usage)
	}
	if err != nil && call != nil && call.parse(p.API, raw) {
		return "", nil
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
