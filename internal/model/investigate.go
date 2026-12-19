package model

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
)

// HintTool is a capability for this question only. The link layer binds the
// installation, player and arguments. The model selects only the name.
type HintTool struct {
	Name, Description string
	Read              func(context.Context) (any, error)
}

type hintCall struct {
	ID, Name string
	// Stateless Responses continuations stay opaque and provider-local.
	encrypted []string
}

type wire = map[string]any

var emptyArgs = json.RawMessage(`{"type":"object","properties":{},"required":[],"additionalProperties":false}`)

func definitions(api string, tools []HintTool) []wire {
	var defs []wire
	for _, tool := range tools {
		d := wire{"name": tool.Name, "description": tool.Description}
		switch api {
		case "messages":
			d["input_schema"] = emptyArgs
		case "chat":
			d["parameters"] = emptyArgs
			d = wire{"type": "function", "function": d}
		case "responses":
			d["type"], d["strict"], d["parameters"] = "function", true, emptyArgs
		}
		defs = append(defs, d)
	}
	return defs
}

func (r *Router) investigate(ctx context.Context, instructions string, scene Scene, tools []HintTool, limit int) (string, error) {
	p := r.routes[Hints]
	instructions += " You can inspect this player's game through read-only Afterbaud MCP tools. For questions about the player's state, use the relevant tool before answering. Consult the game guide for rules. Use one tool at a time and follow up when needed. Prefer current observations over older saves. Report amounts with units and distinguish available funds from deposits."
	data, _ := json.Marshal(scene)
	history := []any{message{"user", string(data)}}
	body := wire{"model": p.Model}
	switch p.API {
	case "responses":
		body["instructions"], body["store"], body["max_output_tokens"] = instructions, false, p.MaxTokens
	case "messages":
		body["system"], body["max_tokens"] = instructions, p.MaxTokens
	case "chat":
		history = append([]any{message{"system", instructions}}, history...)
		body["max_tokens"] = p.MaxTokens
	}
	// Each read can run once. Reserve the last inference for an answer and
	// keep the exchange local to this question, including on cancellation.
	remaining := slices.Clone(tools)
	seen := map[string]bool{}
	for round := 0; ; round++ {
		var call *hintCall
		if round < min(3, limit-1) && len(remaining) > 0 {
			call = &hintCall{}
			body["tools"] = definitions(p.API, remaining)
			if p.API == "messages" {
				body["tool_choice"] = wire{"type": "auto", "disable_parallel_tool_use": true}
			} else {
				body["parallel_tool_calls"] = false
			}
		} else {
			delete(body, "tools")
			delete(body, "tool_choice")
			delete(body, "parallel_tool_calls")
		}
		if p.API == "responses" {
			body["input"] = history
		} else {
			body["messages"] = history
		}
		raw, err := json.Marshal(body)
		if err != nil || len(raw) > p.ContextBytes {
			return "", errors.New("input exceeds model context allowance")
		}
		answer, err := r.exchange(ctx, Hints, raw, call)
		if err != nil || answer != "" {
			return answer, err
		}
		if call == nil || seen[call.ID] {
			return "", ErrReply
		}
		i := slices.IndexFunc(remaining, func(t HintTool) bool { return t.Name == call.Name })
		if i < 0 {
			return "", ErrReply
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		seen[call.ID] = true
		result, err := remaining[i].Read(ctx)
		if err != nil {
			return "", err
		}
		remaining = slices.Delete(remaining, i, i+1)
		// Only a local capability can return a typed Skill. Never accept
		// tool definitions or routing decisions from remote JSON results.
		if guide, ok := result.(Skill); ok {
			remaining = append(remaining, guide.Tools...)
			result = wire{"title": guide.Title, "game_guide": guide.Instructions}
		}
		output, err := json.Marshal(result)
		if err != nil || result == nil {
			output = []byte(`{"error":"Read unavailable. Try another relevant tool or explain what to check."}`)
		}
		next := call.appendResult(p.API, history, string(output))
		// A large reference can exceed a small local model's allowance.
		// Leave room to explain a failed read instead of losing the question.
		encoded, _ := json.Marshal(next[len(history):])
		if len(raw)+len(encoded) > p.ContextBytes {
			next = call.appendResult(p.API, history, `{"error":"Result exceeds context limit."}`)
		}
		history = next
	}
}

// Rebuild the assistant turn from validated fields. Never replay arbitrary
// provider output, tool arguments, or private reasoning as game data.
func (c hintCall) appendResult(api string, h []any, result string) []any {
	switch api {
	case "responses":
		for _, blob := range c.encrypted {
			h = append(h, wire{"type": "reasoning", "summary": []any{}, "encrypted_content": blob})
		}
		return append(h, wire{"type": "function_call", "name": c.Name, "call_id": c.ID, "arguments": "{}"},
			wire{"type": "function_call_output", "call_id": c.ID, "output": result})
	case "messages":
		return append(h, wire{"role": "assistant", "content": []wire{{"type": "tool_use", "id": c.ID, "name": c.Name, "input": wire{}}}},
			wire{"role": "user", "content": []wire{{"type": "tool_result", "tool_use_id": c.ID, "content": result}}})
	default:
		return append(h, wire{"role": "assistant", "tool_calls": []wire{{"type": "function", "id": c.ID, "function": wire{"name": c.Name, "arguments": "{}"}}}},
			wire{"role": "tool", "tool_call_id": c.ID, "content": result})
	}
}

var callID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// Only one completed, parameterless function call can continue the loop.
// Normal text answers still pass the existing provider-specific parser.
func (c *hintCall) parse(api string, raw []byte) bool {
	var args string
	switch api {
	case "chat":
		var r struct {
			Error   json.RawMessage
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct {
					Role    string
					Refusal json.RawMessage
					Legacy  json.RawMessage `json:"function_call"`
					Calls   []struct {
						ID, Type string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
		}
		if json.Unmarshal(raw, &r) != nil || present(r.Error) || len(r.Choices) != 1 || r.Choices[0].Finish != "tool_calls" {
			return false
		}
		m := r.Choices[0].Message
		if m.Role != "assistant" || present(m.Refusal) || present(m.Legacy) || len(m.Calls) != 1 || m.Calls[0].Type != "function" {
			return false
		}
		b := m.Calls[0]
		c.ID, c.Name, args = b.ID, b.Function.Name, b.Function.Arguments
	case "messages":
		var r struct {
			Error      json.RawMessage
			Type, Role string
			Stop       string `json:"stop_reason"`
			Content    []struct {
				ID, Type, Name string
				Input          json.RawMessage
			}
		}
		if json.Unmarshal(raw, &r) != nil || present(r.Error) || r.Type != "message" || r.Role != "assistant" || r.Stop != "tool_use" {
			return false
		}
		for _, b := range r.Content {
			if b.Type == "text" {
				continue
			}
			if b.Type != "tool_use" || c.ID != "" || b.ID == "" {
				return false
			}
			c.ID, c.Name, args = b.ID, b.Name, string(b.Input)
		}
	case "responses":
		var r struct {
			Status     string
			Error      json.RawMessage
			Incomplete json.RawMessage `json:"incomplete_details"`
			Output     []struct {
				Type, Name, Status, Arguments string
				Encrypted                     string `json:"encrypted_content"`
				ID                            string `json:"call_id"`
			}
		}
		if json.Unmarshal(raw, &r) != nil || present(r.Error) || present(r.Incomplete) || r.Status != "completed" {
			return false
		}
		for _, b := range r.Output {
			if b.Type == "reasoning" && (b.Status == "" || b.Status == "completed") && c.ID == "" {
				if b.Encrypted != "" {
					c.encrypted = append(c.encrypted, b.Encrypted)
				}
				continue
			}
			if b.Type != "function_call" || b.Status != "completed" || c.ID != "" || b.ID == "" {
				return false
			}
			c.ID, c.Name, args = b.ID, b.Name, b.Arguments
		}
	}
	var params map[string]json.RawMessage
	return callID.MatchString(c.ID) && json.Unmarshal([]byte(args), &params) == nil && params != nil && len(params) == 0
}
