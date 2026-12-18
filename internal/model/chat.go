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
	return &Router{routes: r.routes, usesBoardKey: usesKey}
}

func (r *Router) complete(ctx context.Context, task Task, instructions string, input any) (string, error) {
	p := r.routes[task]
	if p == nil {
		return "", errors.New("no profile configured for this model task")
	}
	if r.Remaining(task) == 0 {
		return "", ErrBudget
	}
	data, err := json.Marshal(input)
	if err != nil || len(instructions)+len(data) > p.ContextBytes {
		return "", errors.New("input exceeds model context allowance")
	}
	body, err := json.Marshal(struct {
		Model     string    `json:"model"`
		MaxTokens int       `json:"max_tokens"`
		Messages  []message `json:"messages"`
	}{p.Model, p.MaxTokens, []message{{"system", instructions}, {"user", string(data)}}})
	if err != nil {
		return "", errors.New("invalid model input")
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("invalid model request")
	}
	req.Header.Set("Content-Type", "application/json")
	var key string
	if p.KeyRef != "" {
		key, err = profile.EndpointSecret(ctx, p.KeyRef, p.Endpoint)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(key) != key || key == os.Getenv("AFTERBAUD_MCP_TOKEN") || (r.usesBoardKey != nil && r.usesBoardKey(key)) {
			return "", errors.New("use a separate model credential")
		}
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := p.reserve(); err != nil {
		return "", err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("model request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("model endpoint declined request")
	}
	const maxBody = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	var response struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				message
				ToolCalls    json.RawMessage `json:"tool_calls"`
				FunctionCall json.RawMessage `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Completion int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, &response) != nil || len(response.Choices) != 1 || response.Usage.Completion < 0 || response.Usage.Completion > p.MaxTokens {
		return "", errors.New("invalid chat completions response")
	}
	c := response.Choices[0]
	m := c.Message
	text := strings.TrimSpace(m.Content)
	if (c.Finish != "" && c.Finish != "stop") || (m.Role != "" && m.Role != "assistant") || present(m.ToolCalls) || present(m.FunctionCall) ||
		text == "" || strings.HasPrefix(text, "/") || !printable(text) || (key != "" && strings.Contains(text, key)) {
		return "", errors.New("unsafe or incomplete model response")
	}
	return text, nil
}

func present(raw json.RawMessage) bool {
	return raw != nil && string(raw) != "null"
}
