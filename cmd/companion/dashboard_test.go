package main

import (
	"afterbaud-companion/internal/night"
	"afterbaud-companion/internal/profile"
	"testing"
)

func TestPlanetObjectives(t *testing.T) {
	for _, tc := range []struct {
		draft bool
		want  string
	}{{false, "survey captain"}, {true, "draft one hold, no submit"}} {
		s := night.Status{Jobs: []night.Job{{Game: "kitty-planets", DraftHold: tc.draft}}}
		if got := project(profile.Profile{}, s, "").Jobs[0].Goal; got != tc.want {
			t.Errorf("goal %q, want %q", got, tc.want)
		}
	}
}
