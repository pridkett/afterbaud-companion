package shift

import (
	"encoding/json"
	"fmt"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/notebook"
	"afterbaud-companion/internal/policy"
)

func TestBREAuthority(t *testing.T) {
	_, _, o := seed(t)
	o.Heal = false
	o.BuyRegion = true
	if o.Validate() == nil {
		t.Fatal("purchase authority crossed installations")
	}
	o.Game = "bre"
	if o.Validate() == nil {
		t.Fatal("accepted DOS installation")
	}
	o.Game = breID
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, field := range []*bool{&o.Heal, &o.Resume, &o.Create} {
		*field = true
		if o.Validate() == nil {
			t.Fatal("unsafe BRE permission")
		}
		*field = false
	}
}

func TestBRELimits(t *testing.T) {
	for _, tc := range []struct {
		name        string
		gold, price int
		want        string
	}{
		{"at reserve", 2412, 1412, "6"},
		{"below reserve", 2411, 1412, "0"},
		{"max price", 6000, 5000, "6"},
		{"over cap", 6001, 5001, "0"},
		{"missing quote", 2600, 0, ""},
		{"conflicting quote", 2600, 1412, ""},
		{"no authority", 2600, 1412, "0"},
		{"wrong realm", 2600, 1412, ""},
		{"wrong phase", 2600, 1412, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, p, o := seed(t)
			p.Games = []string{breID}
			o.Game, o.Heal, o.BuyRegion = breID, false, tc.name != "no authority"
			book, err := notebook.Open(p, breID, o.Character)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = book.Prepare(); err != nil {
				t.Fatal(err)
			}
			y := year{session: &session{opts: o, book: book}, phase: "production", last: -1, start: realm{Left: 8}}
			price, step := tc.price, 10
			name := o.Character
			switch tc.name {
			case "conflicting quote":
				price++
			case "wrong phase":
				step = 0
			case "wrong realm":
				name = "Other"
			}
			state := json.RawMessage(fmt.Sprintf(`{"realm":%q,"years_played":0,"turns_left":8,"turn_step":%d,
      "gold":%d,"food":900,"bank":0,"next_price":%d,
      "regions":{"coastal":3,"river":0,"agricultural":2,"desert":5,"industrial":0,"urban":0,"mountain":5,"technology":0,"waste":0},
      "items":[{},{},{},{},{},{"item":"Regions","price":%d,"owned":15}]}`, name, step, tc.gold, tc.price, price))
			d := y.decide(t.Context(), console.Frame{Prompt: "spending", State: state})
			if d.Keys != tc.want {
				t.Fatal(d)
			}
			if d.Keys != "6" {
				return
			}
			stepAt := func(prompt string) console.Decision {
				return y.decide(t.Context(), console.Frame{Prompt: prompt, State: json.RawMessage(`{"turns_left":8}`), Max: new(1), Default: new(0)})
			}
			if stepAt("buy_region_type").Keys != "A" {
				t.Fatal("wrong terrain")
			}
			buy := stepAt("buy_agricultural")
			if buy.Keys != "1\n" || buy.Op.Action&policy.Purchase == 0 || buy.Op.Cost.Resources["gold"] != tc.price || y.resources["gold"] != tc.gold-reserveGold {
				t.Fatal("wrong purchase cost")
			}
			if stepAt("buy_agricultural").Keys != "" || y.decide(t.Context(), console.Frame{Prompt: "spending", State: state}).Keys != "" {
				t.Fatal("repeated or accepted unconfirmed purchase")
			}
		})
	}
}

func TestBREStops(t *testing.T) {
	for _, prompt := range []string{"trade_offer", "read_message", "pay_regions", "feed_people", "continue_turn"} {
		y := year{session: &session{}, last: -1}
		d := y.production(console.Frame{Prompt: prompt, Max: new(10), Default: new(10), Required: new(11)})
		if d.Keys != "" {
			t.Fatalf("answered %s", prompt)
		}
	}
	y := year{session: &session{}, last: -1}
	due := console.Frame{Prompt: "pay_regions", Max: new(10), Default: new(10), Required: new(10)}
	if y.production(due).Keys != "\n" || y.production(due).Keys != "" {
		t.Fatal("repeated payment")
	}
}
