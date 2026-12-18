package link

import (
	"regexp"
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
