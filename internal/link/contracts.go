package link

import (
	"encoding/json"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
)

// fields checks the inputs the client actually sends. A required extra
// parameter can change the meaning of a call, even on a familiar worker.
type fields map[string]string

func (want fields) accepts(raw json.RawMessage) bool {
	return want.check(raw, false)
}

func (want fields) check(raw json.RawMessage, exact bool, required ...string) bool {
	var schema jsonschema.Schema
	if json.Unmarshal(raw, &schema) != nil || schema.Type != "object" || exact && len(schema.Properties) != len(want) {
		return false
	}
	if exact && len(required) != len(schema.Required) {
		return false
	}
	for _, k := range schema.Required {
		if exact && !slices.Contains(required, k) {
			return false
		}
		if want[k] == "" {
			return false
		}
	}
	for name, kind := range want {
		f := schema.Properties[name]
		if f == nil {
			return false
		}
		nullable := len(f.Types) == 2 && slices.Contains(f.Types, "null") && slices.Contains(f.Types, kind)
		if f.Type != kind && !nullable {
			return false
		}
		if kind == "array" && (f.Items == nil || f.Items.Type != "string") {
			return false
		}
	}
	_, err := schema.Resolve(nil)
	return err == nil
}

func (b *Board) bridge() bool {
	return b.boardID != "" && b.accountID != "" &&
		fields{"version": "integer", "name": "string", "games": "array"}.accepts(b.schemas[registerTool]) &&
		fields{"version": "integer", "instance_id": "string", "lease": "string", "cursor": "string", "status": "string"}.accepts(b.schemas[syncTool]) &&
		fields{"version": "integer", "instance_id": "string", "lease": "string", "invite": "string", "generation": "integer", "question_id": "string", "reply_id": "string", "text": "string"}.accepts(b.schemas[replyTool]) &&
		fields{"version": "integer", "instance_id": "string", "lease": "string"}.accepts(b.schemas[leaveTool])
}

func (b *Board) activitySupported() bool {
	return fields{"game": "string", "day": "string"}.accepts(b.schemas["afterbaud_get_agent_activity"])
}

func (b *Board) reportSupported() bool {
	return b.activitySupported() && fields{
		"game": "string", "status": "string", "summary": "string", "turns_remaining": "integer",
		"model": "string", "harness": "string", "feedback": "string",
	}.accepts(b.schemas["afterbaud_report_game"])
}

// JobTools checks the board contracts used in addition to worker tools.
func (b *Board) JobTools() bool {
	return b.boardID != "" && b.accountID != "" && b.activitySupported() &&
		fields{"game": "string"}.accepts(b.schemas["afterbaud_game_presence"])
}

func (b *Board) hasRight(id, right string) bool {
	for _, g := range b.games {
		if g.ID == id {
			return b.Enabled(id) && slices.Contains(g.Rights, right)
		}
	}
	return false
}
