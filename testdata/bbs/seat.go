// Included only in the Go test overlay. Exercise the same presence hook
// as a live terminal launch without logging in or sending terminal input.
package bbs

import "github.com/pridkett/afterbaud/internal/hub"

func (a *App) FixtureTerminal(game string, account int64) func() {
	s := &session{app: a, handle: &hub.Handle{ID: "fixture"}}
	s.user.ID, s.user.Alias = account, "Traveller"
	return s.presenceHooks(game).Start()
}
