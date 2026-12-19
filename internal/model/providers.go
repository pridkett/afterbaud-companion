package model

import (
	"encoding/json"
	"errors"
	"regexp"
)

var (
	ErrRateLimit = errors.New("model rate limit reached")
	ErrReply     = errors.New("unsafe or incomplete model response")
)

type Usage struct {
	Input  *int `json:"input_tokens"`
	Output *int `json:"output_tokens"`
}

const choiceName = "choose_option"
const choiceSchema = `{"type":"object","properties":{"index":{"type":"integer"}},"required":["index"],"additionalProperties":false}`

// Count provider-specific planning instructions and the full tool definition
// against the same context allowance as the serialized task projection.
func (p Profile) request(task Task, instructions string, input any) ([]byte, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return nil, errors.New("invalid model input")
	}
	body := map[string]any{"model": p.Model}
	user := message{"user", string(data)}
	size := len(data)
	if task == Planning && p.API == "chat" {
		instructions += " Return only the zero-based decimal index."
	} else if task == Planning {
		instructions += " Call choose_option with the zero-based index of the selected option."
		tool := map[string]any{"name": choiceName}
		if p.API == "messages" {
			tool["input_schema"] = json.RawMessage(choiceSchema)
			body["tool_choice"] = map[string]any{"type": "tool", "name": choiceName, "disable_parallel_tool_use": true}
		} else {
			tool["type"], tool["parameters"], tool["strict"] = "function", json.RawMessage(choiceSchema), true
			body["tool_choice"] = map[string]string{"type": "function", "name": choiceName}
			body["parallel_tool_calls"] = false
		}
		tools, err := json.Marshal([]any{tool})
		if err != nil {
			return nil, errors.New("invalid planning schema")
		}
		size += len(tools)
		body["tools"] = json.RawMessage(tools)
	}
	if size+len(instructions) > p.ContextBytes {
		return nil, errors.New("input exceeds model context allowance")
	}
	switch p.API {
	case "chat":
		body["messages"], body["max_tokens"] = []message{{"system", instructions}, user}, p.MaxTokens
	case "messages":
		body["system"], body["messages"], body["max_tokens"] = instructions, []message{user}, p.MaxTokens
	case "responses":
		body["instructions"], body["input"] = instructions, user.Content
		body["max_output_tokens"], body["store"] = p.MaxTokens, false
	default:
		return nil, errors.New("unknown model API")
	}
	return json.Marshal(body)
}

func (p Profile) parse(task Task, raw []byte) (string, Usage, error) {
	switch p.API {
	case "chat":
		return parseChat(raw)
	case "messages":
		return parseMessages(task, raw)
	case "responses":
		return parseResponses(task, raw)
	}
	return "", Usage{}, ErrReply
}

func parseChat(raw []byte) (string, Usage, error) {
	var response struct {
		Error   json.RawMessage
		Choices []struct {
			Finish  json.RawMessage `json:"finish_reason"`
			Message struct {
				message
				ToolCalls    json.RawMessage `json:"tool_calls"`
				FunctionCall json.RawMessage `json:"function_call"`
				Refusal      json.RawMessage
			}
		}
		Usage struct {
			Prompt     *int `json:"prompt_tokens"`
			Completion *int `json:"completion_tokens"`
		}
	}
	if json.Unmarshal(raw, &response) != nil {
		return "", Usage{}, ErrReply
	}
	usage := Usage{response.Usage.Prompt, response.Usage.Completion}
	if present(response.Error) || len(response.Choices) != 1 {
		return "", usage, ErrReply
	}
	c := response.Choices[0]
	m := c.Message
	// Some local chat shims omit role and finish_reason entirely.
	if (c.Finish != nil && string(c.Finish) != `"stop"`) || (m.Role != "" && m.Role != "assistant") || present(m.ToolCalls) || present(m.FunctionCall) || present(m.Refusal) {
		return "", usage, ErrReply
	}
	return m.Content, usage, nil
}

// Accept exactly one integer field, including in the nested JSON string
// returned by Responses. A struct decoder alone silently accepts duplicate
// keys, case variants, nulls and extra fields.
var indexArgument = regexp.MustCompile(`^[ \t\r\n]*\{[ \t\r\n]*"index"[ \t\r\n]*:[ \t\r\n]*(0|[1-9][0-9]*)[ \t\r\n]*\}[ \t\r\n]*$`)

func proposal(name string, args []byte, usage Usage) (string, Usage, error) {
	m := indexArgument.FindSubmatch(args)
	if name != choiceName || m == nil {
		return "", usage, ErrReply
	}
	// Plan checks the range and maps this index back to a caller-owned option.
	return string(m[1]), usage, nil
}

func parseMessages(task Task, raw []byte) (string, Usage, error) {
	var r struct {
		Type, Role string
		Error      json.RawMessage
		Stop       string `json:"stop_reason"`
		Usage      Usage
		Content    []struct {
			Type, Name, Text string
			Input            json.RawMessage
		}
	}
	if json.Unmarshal(raw, &r) != nil {
		return "", Usage{}, ErrReply
	}
	// Only leading reasoning metadata may accompany the one answer.
	for len(r.Content) > 0 {
		block := r.Content[0]
		if block.Type != "thinking" && block.Type != "redacted_thinking" {
			break
		}
		if block.Name != "" || block.Text != "" || present(block.Input) {
			return "", r.Usage, ErrReply
		}
		r.Content = r.Content[1:]
	}
	if r.Type != "message" || r.Role != "assistant" || present(r.Error) || len(r.Content) != 1 {
		return "", r.Usage, ErrReply
	}
	b := r.Content[0]
	if task == Planning && r.Stop == "tool_use" && b.Type == "tool_use" && b.Text == "" {
		return proposal(b.Name, b.Input, r.Usage)
	}
	if task != Planning && r.Stop == "end_turn" && b.Type == "text" && b.Name == "" && !present(b.Input) {
		return b.Text, r.Usage, nil
	}
	return "", r.Usage, ErrReply
}

func parseResponses(task Task, raw []byte) (string, Usage, error) {
	var r struct {
		Status     string
		Error      json.RawMessage
		Incomplete json.RawMessage `json:"incomplete_details"`
		Usage      Usage
		Output     []struct {
			Type, Status, Role, Name, Arguments string
			Content                             []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(raw, &r) != nil {
		return "", Usage{}, ErrReply
	}
	// Reasoning items may omit status. Never pass their text or summaries
	// to a caller, even when there is no following message or proposal.
	for len(r.Output) > 0 && r.Output[0].Type == "reasoning" {
		item := r.Output[0]
		if (item.Status != "" && item.Status != "completed") || item.Name != "" || item.Arguments != "" {
			return "", r.Usage, ErrReply
		}
		r.Output = r.Output[1:]
	}
	if r.Status != "completed" || present(r.Error) || present(r.Incomplete) || len(r.Output) != 1 {
		return "", r.Usage, ErrReply
	}
	b := r.Output[0]
	if b.Status != "completed" {
		return "", r.Usage, ErrReply
	}
	if task == Planning && b.Type == "function_call" && len(b.Content) == 0 {
		return proposal(b.Name, []byte(b.Arguments), r.Usage)
	}
	if task != Planning && b.Type == "message" && b.Role == "assistant" && b.Name == "" && b.Arguments == "" && len(b.Content) == 1 && b.Content[0].Type == "output_text" {
		return b.Content[0].Text, r.Usage, nil
	}
	return "", r.Usage, ErrReply
}
