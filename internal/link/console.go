package link

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ErrDeclined distinguishes an explicit board refusal from an uncertain
// transport failure. Never infer a successful step from either.
var ErrDeclined = errDeclined

// Seats is a private projection for the authenticated account. Neither
// aliases nor recent activity convey ownership of a session.
type Seats struct {
	Occupied bool `json:"-"`
	Terminal bool `json:"terminal"`
	Console  bool `json:"console"`
}

func (b *Board) Presence(ctx context.Context, game string) (Seats, error) {
	if !b.Enabled(game) || !b.HasTool("afterbaud_game_presence") {
		return Seats{}, errDeclined
	}
	var result struct {
		Game    string            `json:"game"`
		Players []json.RawMessage `json:"players"`
		Self    struct{ Terminal, Console *bool }
	}
	if err := b.call(ctx, "afterbaud_game_presence", map[string]string{"game": game}, &result); err != nil {
		return Seats{}, err
	}
	if result.Game != game || result.Self.Terminal == nil || result.Self.Console == nil {
		return Seats{}, errors.New("board lacks private seat information")
	}
	return Seats{Terminal: *result.Self.Terminal, Console: *result.Self.Console, Occupied: len(result.Players) > 0}, nil
}

func (b *Board) gameTool(game, suffix string) string {
	if !b.Enabled(game) || suffix == "" {
		return ""
	}
	for _, g := range b.games {
		if g.ID == game && g.Prefix != "" {
			name := g.Prefix + suffix
			if strings.HasPrefix(name, "afterbaud_") || strings.HasPrefix(name, "renegade_") || !b.tools[name] {
				return ""
			}
			for _, other := range b.games {
				if other.ID != game && len(other.Prefix) > len(g.Prefix) && strings.HasPrefix(name, other.Prefix) {
					return ""
				}
			}
			return name
		}
	}
	return ""
}

// GameSchema returns the advertised input object for an enabled installation.
// Each adapter must still allowlist operations and enforce its own policy.
func (b *Board) GameSchema(game, suffix string) json.RawMessage {
	return append(json.RawMessage(nil), b.schemas[b.gameTool(game, suffix)]...)
}

// ConsoleCall is restricted to the stepped text interface. The driver
// validates ownership, policy, prompt and exact replay arguments first.
func (b *Board) ConsoleCall(ctx context.Context, game, tool string, args json.RawMessage, out any) error {
	switch tool {
	case "open_console", "console_input", "close_console":
	default:
		return errDeclined
	}
	name := b.gameTool(game, tool)
	if name == "" || !json.Valid(args) {
		return errDeclined
	}
	return b.call(ctx, name, args, out)
}
