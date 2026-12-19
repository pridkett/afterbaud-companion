package link

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"afterbaud-companion/internal/model"
)

// A worker opts in explicitly. ReadOnlyHint alone also covers mail, paid
// observations and session tools, none of which are safe to infer from a name.
const skillTool = "companion_skill"

func skillText(s string, limit int) bool {
	return len(s) <= limit && strings.TrimSpace(s) != "" && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) && r != '\n' }) < 0
}

func (b *Board) skillRead(game, suffix string) string {
	if !playerTool.MatchString(suffix) || len(suffix) > 64 ||
		strings.HasPrefix(suffix, "admin_") || strings.HasPrefix(suffix, "operator_") ||
		strings.Contains(suffix, "console") || strings.Contains(suffix, "mail") || strings.Contains(suffix, "message") {
		return ""
	}
	name := b.gameTool(game, suffix)
	if name == "" || !b.readOnly[name] || !(fields{}).check(b.schemas[name], true) {
		return ""
	}
	return name
}

// SkillGames checks the advertised tools without fetching any guides.
func (b *Board) SkillGames() []string {
	var ids []string
	for _, g := range b.games {
		if b.hasRight(g.ID, "read") && b.skillRead(g.ID, skillTool) != "" {
			ids = append(ids, g.ID)
		}
	}
	return ids
}

// Skill discovers game-authored advice on demand, never during scan or idle
// polls. Bind every callable to the actual authenticated installation.
func (b *Board) Skill(ctx context.Context, game string) (model.Skill, error) {
	if !b.hasRight(game, "read") {
		return model.Skill{}, errDeclined
	}
	name := b.skillRead(game, skillTool)
	if name == "" {
		return model.Skill{}, nil
	}
	lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	read, _, err := b.RefreshGrant(lookup, game)
	if err != nil || !read {
		return model.Skill{}, errDeclined
	}
	var manifest struct {
		Version             int
		Title, Instructions string
		Tools               []string
	}
	if err = b.call(lookup, name, struct{}{}, &manifest); err != nil {
		return model.Skill{}, err
	}
	if manifest.Version != 1 ||
		!skillText(manifest.Title, 96) || !skillText(manifest.Instructions, 4096) ||
		len(manifest.Tools) > 16 {
		return model.Skill{}, errors.New("unsupported game skill")
	}
	skill := model.Skill{Title: manifest.Title, Instructions: manifest.Instructions}
	seen := map[string]bool{skillTool: true}
	for _, suffix := range manifest.Tools {
		name := b.skillRead(game, suffix)
		desc := b.descriptions[name]
		if seen[suffix] || name == "" || !skillText(desc, 512) {
			continue
		}
		seen[suffix] = true
		skill.Tools = append(skill.Tools, model.HintTool{Name: suffix, Description: desc, Read: func(ctx context.Context) (any, error) {
			lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			read, _, err := b.RefreshGrant(lookup, game)
			if err != nil || !read || b.skillRead(game, suffix) != name {
				return nil, errDeclined
			}
			var result json.RawMessage
			if b.call(lookup, name, struct{}{}, &result) != nil ||
				len(result) > 16<<10 || len(result) == 0 || result[0] != '{' {
				return nil, nil
			}
			return result, nil
		}})
	}
	return skill, nil
}
