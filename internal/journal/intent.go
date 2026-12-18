package journal

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	toolName  = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,160}$`)
	sensitive = regexp.MustCompile(`(?i)token|credential|password|passwd|secret|authorization|api[_-]?key|cookie|access[_-]?key|private[_-]?key|board[_-]?key|mcp[_-]?key|^lease$|lease[_-]?key|^auth$|^headers?$|^key$`)
)

func (in Intent) valid() bool {
	if !toolName.MatchString(in.Tool) || len(in.Args) > 32<<10 || !utf8.ValidString(in.Args) || !json.Valid([]byte(in.Args)) {
		return false
	}
	// Scan the original object before decoding replay fields. Refuse duplicate
	// names, which can otherwise produce different interpretations on replay.
	dec := json.NewDecoder(strings.NewReader(in.Args))
	if first, _ := dec.Token(); first != json.Delim('{') || !safeFields(dec, true, 0) {
		return false
	}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(in.Args), &args) != nil {
		return false
	}
	field := func(key string) string {
		var s string
		json.Unmarshal(args[key], &s)
		return s
	}
	switch in.Replay {
	case Never:
		return true
	case Console:
		var step int
		return strings.TrimSpace(field("session")) != "" && field("keys") != "" &&
			json.Unmarshal(args["step"], &step) == nil && step > 0
	case Structured:
		for _, key := range []string{"action_id", "request_id", "command_id"} {
			if strings.TrimSpace(field(key)) != "" {
				return true
			}
		}
	}
	return false
}

// safeFields starts just after an opening brace or bracket.
func safeFields(dec *json.Decoder, object bool, depth int) bool {
	if depth > 16 {
		return false
	}
	names := map[string]bool{}
	for dec.More() {
		if object {
			token, err := dec.Token()
			name, ok := token.(string)
			if err != nil || !ok || names[name] || sensitive.MatchString(name) {
				return false
			}
			names[name] = true
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		if open, ok := token.(json.Delim); ok && !safeFields(dec, open == '{', depth+1) {
			return false
		}
		if str, ok := token.(string); ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(str)), "bearer ") {
			return false
		}
	}
	_, err := dec.Token()
	return err == nil
}
