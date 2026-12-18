package structured

import (
	"crypto/rand"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

type contract struct {
	Tool
	raw    string
	schema *jsonschema.Resolved
}

// Supported is a local capability check. The adapter supplies the known
// meanings. Neither a matching name nor a readOnlyHint qualifies a tool.
func Supported(raw json.RawMessage, t Tool) bool {
	_, ok := compile(raw, t)
	return ok
}

func compile(raw json.RawMessage, t Tool) (contract, bool) {
	var s jsonschema.Schema
	if json.Unmarshal(raw, &s) != nil || s.Type != "object" || len(t.Fields) != len(s.Properties) {
		return contract{}, false
	}
	for k, want := range t.Fields {
		field := s.Properties[k]
		if field == nil || want == "" {
			return contract{}, false
		}
		nullable := len(field.Types) == 2 && slices.Contains(field.Types, want) && slices.Contains(field.Types, "null")
		if field.Type != want && !nullable {
			return contract{}, false
		}
	}
	for _, k := range s.Required {
		if t.Fields[k] == "" {
			return contract{}, false
		}
	}
	for _, k := range []string{"action_id", "command_id", "request_id"} {
		if t.Fields[k] != "" && t.ID != k {
			return contract{}, false
		}
	}
	if t.Kind == Paid || t.Kind == Write {
		if (t.ID != "action_id" && t.ID != "request_id" && t.ID != "command_id") || t.Fields[t.ID] != "string" ||
			(t.Fields["expected_revision"] != "string" && t.Fields["expected_revision"] != "integer") ||
			t.Ack == nil || t.ReplayFor < 0 {
			return contract{}, false
		}
	} else if t.ID != "" || t.ReplayFor != 0 {
		return contract{}, false
	}
	switch t.Kind {
	case Free, Paid, Write, Open:
	case Close:
		if t.Ack == nil {
			return contract{}, false
		}
	case Wait:
		if t.Fields["since"] != "string" || t.Fields["timeout_ms"] != "integer" {
			return contract{}, false
		}
	default:
		return contract{}, false
	}
	resolved, err := s.Resolve(nil)
	return contract{t, string(raw), resolved}, err == nil
}

func (p *player) discover() bool {
	p.tools = map[string]contract{}
	s := p.opts.Session
	for name, t := range p.opts.Tools {
		c, ok := compile(p.board.GameSchema(p.target.Game, name), t)
		if name == "" || !ok {
			return false
		}
		for _, field := range []string{"session", "session_id"} {
			if t.Fields[field] != "" && (s == nil || s.Field != field || t.Fields[field] != "string" || t.Kind == Open) {
				return false
			}
		}
		p.tools[name] = c
	}
	if p.tools[p.opts.Read].Kind != Free {
		return false
	}
	if s != nil {
		if s.Acquire == nil || p.tools[s.Open].Kind != Open || p.tools[s.Close].Kind != Close ||
			(s.Field != "session" && s.Field != "session_id") || p.tools[s.Close].Fields[s.Field] != "string" {
			return false
		}
		// Never acquire a handle if this installation needs additional
		// arguments to release it.
		for _, k := range p.tools[s.Close].schema.Schema().Required {
			if k != s.Field {
				return false
			}
		}
		if p.tools[s.Open].Fields["ruler_id"] != "" && s.Args["ruler_id"] != p.target.Character {
			return false
		}
	}
	return true
}

const waitLimit = 5 * time.Second

// Encode a single wire object. The planner cannot supply any control
// fields, even when the server accepts arbitrary additional properties.
func (p *player) encode(t contract, args map[string]any, rev any) json.RawMessage {
	wire := map[string]any{}
	for k := range args {
		switch k {
		case "action_id", "request_id", "command_id", "expected_revision", "session", "session_id", "since", "timeout_ms":
			return nil
		}
		if t.Fields[k] == "" {
			return nil
		}
	}
	maps.Copy(wire, args)
	if t.ID != "" {
		wire[t.ID] = rand.Text()
	}
	if t.Fields["expected_revision"] != "" {
		if rev == nil {
			return nil
		}
		wire["expected_revision"] = rev
	}
	if s := p.opts.Session; s != nil && t.Fields[s.Field] != "" {
		if p.session == "" {
			return nil
		}
		wire[s.Field] = p.session
	}
	if t.Kind == Wait {
		wire["since"] = rev
		wire["timeout_ms"] = waitLimit.Milliseconds()
	}
	raw, err := json.Marshal(wire)
	var value any
	if err != nil || len(raw) > 32<<10 || json.Unmarshal(raw, &value) != nil || t.schema.Validate(value) != nil {
		return nil
	}
	return raw
}
