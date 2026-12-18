package link

import (
	"fmt"
	"slices"
	"strings"
)

type terminalGame struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Catalog never probes a game. The CLI supplies its compiled solo adapters
// so the transport does not need to import the job drivers.
func (b *Board) Catalog() []string { return b.CatalogWithSolo(nil) }

func (b *Board) CatalogWithSolo(solo func(*Board, string) string) []string {
	var rows []string
	for _, e := range b.GameAccess(solo) {
		rows = append(rows, e.line)
	}
	return rows
}

type Access struct {
	ID, Rights, Advice, Solo, Sharing, Reporting, Note string
	line                                               string
}

func (b *Board) GameAccess(solo func(*Board, string) string) []Access {
	rows := []Access{}
	bridge, reports := b.bridge(), b.reportSupported() && b.boardID != "" && b.accountID != ""
	for _, g := range b.games {
		if strings.HasPrefix(g.ID, "@") {
			continue
		}
		read, write := b.hasRight(g.ID, "read"), b.hasRight(g.ID, "write")
		var methods, notes []string
		if read && bridge {
			methods = append(methods, "board")
		}
		family := b.tipFamily(g.ID)
		if read && write && family != "" {
			methods = append(methods, "listen("+family+")")
		}
		advice, play, reporting := "no", "no", "no"
		if len(methods) > 0 {
			advice = strings.Join(methods, "+")
		}
		if read && write {
			if solo != nil {
				if adapter := solo(b, g.ID); adapter != "" {
					play = adapter
				}
			}
			if reports {
				reporting = "yes"
			}
		}
		switch {
		case len(g.Rights) == 0:
			notes = append(notes, "missing grant")
		case !b.Enabled(g.ID):
			notes = append(notes, "disabled")
		case !b.worker(g):
			notes = append(notes, "worker unavailable or no advertised tools")
		case !write:
			notes = append(notes, "missing Player write grant")
		case !read:
			notes = append(notes, "missing Player read grant")
		case play == "no" && family == "" && b.gameTool(g.ID, "advise") == "":
			notes = append(notes, "unsupported game or schema drift")
		}
		if family != "" {
			notes = append(notes, "advice tools")
		} else if write && b.gameTool(g.ID, "advise") != "" {
			notes = append(notes, "unsupported game or incompatible advice tools")
		}
		if read && b.HasTool(registerTool) && !bridge {
			notes = append(notes, "incompatible private bridge")
		}
		sharing := "no"
		if read && write && family == "exultimate" && b.taskBridge() {
			sharing = "F3-if-offered"
		}
		row := fmt.Sprintf("%s  %s  %s  advice=%s solo=%s sharing=%s reporting=%s", g.ID, g.Prefix, strings.Join(g.Rights, ","), advice, play, sharing, reporting)
		if len(notes) > 0 {
			row += "  " + strings.Join(notes, ", ")
		}
		rows = append(rows, Access{g.ID, strings.Join(g.Rights, ","), advice, play, sharing, reporting, strings.Join(notes, ", "), row})
	}
	for _, g := range b.terminal {
		rows = append(rows, Access{ID: g.ID, Note: "Terminal only", line: fmt.Sprintf("%s  terminal only  advice=no solo=no sharing=no reporting=no  %s", g.ID, g.Name)})
	}
	for _, id := range b.selected {
		if !slices.ContainsFunc(b.games, func(g Game) bool { return g.ID == id }) && !slices.ContainsFunc(b.terminal, func(g terminalGame) bool { return g.ID == id }) {
			rows = append(rows, Access{ID: id, Note: "Grant or installation removed", line: id + "  missing grant or installation removed"})
		}
	}
	return rows
}

func (b *Board) worker(g Game) bool {
	for name := range b.tools {
		if suffix, ok := strings.CutPrefix(name, g.Prefix); ok && b.gameTool(g.ID, suffix) != "" {
			return true
		}
	}
	return false
}
