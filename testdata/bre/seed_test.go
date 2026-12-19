// Run only as an overlay in the native BRE checkout.
package main

import (
	"github.com/pridkett/bre/internal/data"
	"github.com/pridkett/bre/internal/rt"
	"os"
	"testing"
	"time"
)

func TestPrepareBREWorld(t *testing.T) {
	w := data.World{Dir: os.Getenv("BRE_FIXTURE_WORLD")}
	if w.Dir == "" || w.Exists(data.GameDatPath) {
		t.Fatal("need an empty test world")
	}
	if _, err := w.MakeStartupDirs(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(os.Getenv("BRE_FIXTURE_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := data.DecodeGame(raw)
	if err != nil {
		t.Fatal(err)
	}
	today := rt.DayNumber(rt.DateRecFromTime(time.Now()))
	g.Status.LastMaint.Set(today)
	g.Status.ProtectionTurns = 20
	g.Status.TurnsPerDay = 8
	if os.Getenv("BRE_FIXTURE_LONG_DAY") == "1" {
		g.Status.TurnsPerDay = 18
	}
	for i := range g.Empires {
		g.Empires[i].Clear(g.Status.TurnsPerDay, today)
	}
	e := g.Empire('A')
	e.SetName("Example")
	e.SetAccount(os.Getenv("BRE_FIXTURE_ACCOUNT"))
	e.ID = 123
	e.Gold = 100000
	if err := w.SaveGame(g); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.Path("BULLETIN/TDYNEWS.TXT"), []byte("Private news marker\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
}
