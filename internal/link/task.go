package link

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"strings"
)

// A proposal is never decoded from a question, scene or model response.
// The terminal keeps the mapping from the one-time handle to the target.
type proposal struct {
	Operation string `json:"operation"`
	Handle    string `json:"handle"`
}

var taskHandle = regexp.MustCompile("^[A-Za-z0-9_-]{16,64}$")

func (q question) supported() bool {
	if q.Kind == "question" {
		return q.Mode == "tips" && q.Task == nil
	}
	t := q.Task
	return q.Kind == "task" && q.Mode == "once" && t != nil && (t.Operation == "walk" || t.Operation == "pickup") &&
		q.Text == t.Operation && taskHandle.MatchString(t.Handle) && len(q.Scene.Objects) == 1 &&
		strings.TrimSpace(q.Scene.Objects[0].Name) != "" && !strings.EqualFold(strings.TrimSpace(q.Scene.Panel), "private")
}

// A current broker can exchange typed decisions, but only the terminal
// can confirm the installed game's F3 menu is actually available.
func (b *Board) taskBridge() bool {
	var schema struct{ Properties map[string]json.RawMessage }
	if !b.bridge() || json.Unmarshal(b.schemas[replyTool], &schema) != nil {
		return false
	}
	return taskSchema(schema.Properties["task"])
}

// The Go broker represents its optional task pointer as a nullable
// object. Only the non-null form can carry a decision.
func taskSchema(raw json.RawMessage) bool {
	var s jsonschema.Schema
	if json.Unmarshal(raw, &s) != nil {
		return false
	}
	if len(s.Types) == 2 && slices.Contains(s.Types, "null") && slices.Contains(s.Types, "object") {
		s.Type, s.Types = "object", nil
		normalized, err := json.Marshal(&s)
		if err != nil {
			return false
		}
		raw = normalized
	}
	return (fields{"operation": "string", "handle": "string"}).check(raw, true, "operation", "handle")
}
