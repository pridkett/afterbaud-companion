package link

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"afterbaud-companion/internal/model"
)

// Ask is for questions submitted locally. In-game invitations always use
// startHint, which binds every read to the game that sent the invitation.
func (b *Board) Ask(ctx context.Context, r *model.Router, game, text string) (string, error) {
	if !skillText(text, 2048) {
		return "", errors.New("enter a question up to 2048 bytes")
	}
	r = r.WithBoardKey(b.UsesKey)
	if _, err := r.Describe(model.Hints); err != nil {
		return "", err
	}
	scene := model.Scene{Question: text, Panel: "private question"}
	var games []string
	for _, g := range b.games {
		if b.hasRight(g.ID, "read") && (game == "" || g.ID == game) {
			games = append(games, g.ID)
		}
	}
	if len(games) == 0 {
		return "", errors.New("no matching readable game in this profile")
	}
	if len(games) == 1 {
		game = games[0]
		skill, err := b.askSkill(ctx, game)
		if err != nil {
			return "", err
		}
		if skill.Title == "" {
			if answer := b.playerAdvice(ctx, game, &scene); answer != "" {
				return answer, nil
			}
		}
		return r.GuidedHint(ctx, game, scene, skill, 0)
	}

	// Only share the selected installation IDs initially. Resolve skills
	// lazily and bind each game read to a unique local tool name.
	catalog := model.Skill{
		Title: "Afterbaud games",
		Instructions: "Enabled games: " + strings.Join(games, ", ") +
			". Compare saved counters with get_daily_status when offered. Missing counters are unknown." +
			" For a specific game load its guide and use its tools, including recent activity if offered." +
			" Ask which game if ambiguous.",
	}
	ids := b.SkillGames()
	if len(ids) != 0 {
		catalog.Tools = append(catalog.Tools, model.HintTool{Name: "get_daily_status", Description: "Compare saved turns, fights, movement and other available counters across games.", Read: func(ctx context.Context) (any, error) {
			result := make(map[string]map[string]int)
			for _, id := range ids {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				skill, err := b.Skill(ctx, id)
				if err != nil {
					continue
				}
				if stats, err := skill.SavedStats(ctx, ""); err == nil && len(stats) > 0 {
					result[id] = stats
				}
			}
			return result, nil
		}})
	}
	for i, id := range games {
		if !slices.Contains(ids, id) && !b.activitySupported() {
			continue
		}
		catalog.Tools = append(catalog.Tools, model.HintTool{
			Name: fmt.Sprintf("game_%d", i+1), Description: "Enable available guidance and read-only reports for " + id,
			Read: func(ctx context.Context) (any, error) {
				skill, err := b.askSkill(ctx, id)
				if err != nil {
					return nil, err
				}
				for j := range skill.Tools {
					t := &skill.Tools[j]
					t.Description = id + " / " + t.Name + " " + t.Description
					t.Name = fmt.Sprintf("game_%d_read_%d", i+1, j+1)
				}
				return skill, nil
			},
		})
	}
	return r.GuidedHint(ctx, "", scene, catalog, 0)
}

func (b *Board) askSkill(ctx context.Context, id string) (model.Skill, error) {
	skill, err := b.Skill(ctx, id)
	if err == nil && b.activitySupported() {
		history := b.recentActivity(id)
		if !slices.ContainsFunc(skill.Tools, func(t model.HintTool) bool { return t.Name == history.Name }) {
			skill.Tools = append(skill.Tools, history)
		}
	}
	return skill, err
}

// Expose only verified dates, play flags and the latest checkout status
// per day. Never pass player names, report prose or feedback to the model.
func (b *Board) recentActivity(game string) model.HintTool {
	type day struct {
		Date   string `json:"board_date"`
		Played bool   `json:"played"`
		Status string `json:"latest_checkout,omitempty"`
		Turns  *int   `json:"turns_left_at_checkout,omitempty"`
	}
	return model.HintTool{Name: "companion_recent_activity", Description: "Read today's and yesterday's play and latest checkout status, with remaining turns if recorded.", Read: func(ctx context.Context) (any, error) {
		var result []day
		date := ""
		for range 2 {
			read, _, err := b.RefreshGrant(ctx, game)
			if err != nil || !read {
				return nil, errDeclined
			}
			a, err := b.Activity(ctx, game, date)
			if err != nil {
				return nil, err
			}
			d := day{Date: a.Day, Played: a.Played}
			var last time.Time
			for _, report := range a.Reports {
				if report.At.After(last) {
					last, d.Status, d.Turns = report.At, report.Status, report.Turns
				}
			}
			result = append(result, d)
			today, _ := time.Parse(time.DateOnly, a.Day) // validated by Activity
			date = today.AddDate(0, 0, -1).Format(time.DateOnly)
		}
		return result, nil
	}}
}
