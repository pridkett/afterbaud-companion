package link

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

var playerTool = regexp.MustCompile("^[a-z][a-z0-9_]{0,127}$")

// StructuredCall is the transport for trusted structured adapters. Callers
// must verify the schema, operation, current grant and decision first. A
// suffix is relative to one enabled installation, never an MCP tool name.
func (b *Board) StructuredCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	name := b.gameTool(game, tool)
	if name == "" || !playerTool.MatchString(tool) || strings.HasPrefix(tool, "operator_") ||
		strings.HasPrefix(tool, "admin_") || tool == "open_console" || tool == "console_input" || tool == "close_console" ||
		len(args) == 0 || args[0] != '{' || !json.Valid(args) {
		return errDeclined
	}
	for _, other := range b.games {
		if other.ID != game && strings.HasPrefix(name, other.Prefix) && len(other.Prefix) > len(name)-len(tool) {
			return errDeclined
		}
	}
	return b.call(ctx, name, args, out)
}
