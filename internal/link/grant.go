package link

import (
	"context"
	"errors"
	"slices"
)

type permissions struct {
	grants    map[string]Game
	BoardID   string `json:"board_id"`
	AccountID string `json:"account_id"`
	Games     []Game `json:"games"`
	Limits    struct {
		Advisory bool `json:"user_and_key_limits_advisory"`
	} `json:"limits"`
}

func (b *Board) permissions(ctx context.Context) (permissions, error) {
	var p permissions
	if err := b.call(ctx, "afterbaud_get_permissions", map[string]any{}, &p); err != nil {
		return permissions{}, err
	}
	if p.Limits.Advisory {
		return permissions{}, ErrOperator
	}
	p.grants = map[string]Game{}
	for _, g := range p.Games {
		for _, right := range g.Rights {
			if right != "read" && right != "write" {
				return permissions{}, ErrOperator
			}
		}
		if _, found := p.grants[g.ID]; found {
			return permissions{}, errors.New("ambiguous game grants")
		}
		p.grants[g.ID] = g
	}
	return p, nil
}

// RefreshGrant rechecks the authenticated player and the original installation
// binding. Discovery is a ceiling. A larger grant needs a new connection.
func (b *Board) RefreshGrant(ctx context.Context, gameID string) (read, write bool, err error) {
	if !b.Enabled(gameID) {
		return false, false, errDeclined
	}
	p, err := b.permissions(ctx)
	if err != nil {
		return false, false, err
	}
	if b.boardID == "" || b.accountID == "" || b.boardID != p.BoardID || b.accountID != p.AccountID {
		return false, false, ErrIdentity
	}
	current, ok := p.grants[gameID]
	if !ok {
		return false, false, errDeclined
	}
	for _, original := range b.games {
		if original.ID == current.ID && original.Prefix == current.Prefix {
			read = slices.Contains(original.Rights, "read") && slices.Contains(current.Rights, "read")
			write = slices.Contains(original.Rights, "write") && slices.Contains(current.Rights, "write")
			if read || write {
				return read, write, nil
			}
		}
	}
	return false, false, errDeclined
}
