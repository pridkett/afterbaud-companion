package shift

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"afterbaud-companion/internal/console"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/notebook"
)

type marketBoard struct {
	*fixture
	terminal                             bool
	revision, turns, sector, cash, price int
	cargo                                []int
	actions                              []string
	port                                 any
	danger, scanner, changed, survey     bool
}

func (b *marketBoard) Presence(context.Context, string) (link.Seats, error) {
	return link.Seats{Terminal: b.terminal, Console: b.seat}, nil
}

func (b *marketBoard) GameSchema(game, tool string) json.RawMessage {
	if b.seat {
		if tool == "open_console" {
			return json.RawMessage(`{"type":"object","properties":{"new_only":{"type":"boolean"},"register_only":{"type":"boolean"}}}`)
		}
		if tool == "console_input" || tool == "close_console" {
			return b.fixture.GameSchema(game, tool)
		}
	}
	fields := (&route{}).tools()[tool].Fields
	props := map[string]any{}
	for name, kind := range fields {
		props[name] = map[string]string{"type": kind}
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
	return raw
}

func (b *marketBoard) StructuredCall(_ context.Context, _ string, tool string, args json.RawMessage, out any) error {
	type obj = map[string]any
	var in struct {
		Revision string `json:"expected_revision"`
		ID       string `json:"action_id"`
		Fills    []order
	}
	if json.Unmarshal(args, &in) != nil || b.terminal || b.seat {
		b.t.Fatal("unsafe call", tool)
	}
	send := func(val any) error {
		raw, _ := json.Marshal(val)
		return json.Unmarshal(raw, out)
	}
	switch tool {
	case "scan_sector":
		return send(obj{"sector": b.sector, "warps": []int{84}, "market": obj{"port_directions": "BSB", "available": []int{10, 10, 10}}})
	case "plot_course":
		if b.survey {
			return send(obj{"origin": 218, "destination": 84, "turns": 3, "hops": []int{84}})
		}
		return send(obj{"origin": 218, "destination": 124, "turns": 6, "hops": []int{84, 124}})
	case "get_ship":
	default:
		if in.Revision != fmt.Sprint(b.revision) || in.ID == "" {
			b.t.Fatal("missing revision or id")
		}
		b.actions = append(b.actions, tool)
		b.revision++
	}
	receipt := obj{}
	quote := func(price int) order { return order{Commodity: 1, Action: "buy", Quantity: 5, Credits: price} }
	switch tool {
	case "get_ship":
	case "scan_adjacent_holographic":
		b.turns--
		receipt["scan"] = []obj{{"sector": 84, "danger": false}}
	case "autopilot":
		if b.survey {
			b.sector = 84
			b.turns -= 3
			receipt["flight"] = obj{"destination": 84, "visited": []int{84}, "turns_spent": 3, "stop": "arrived"}
			receipt["arrival"] = obj{"sector": 84}
			break
		}
		if !b.danger {
			b.t.Fatal("unexpected flight")
		}
		b.sector = 84
		b.turns -= 3
		receipt["flight"] = obj{"destination": 124, "visited": []int{84}, "turns_spent": 3, "stop": "fighters"}
		receipt["arrival"] = obj{"sector": 84, "blocked_by_fighters": true}
	case "dock_at_port":
		b.turns--
		b.port = obj{"commodity": 1, "action": "buy", "max": 10}
	case "quote_port_trade":
		b.port = obj{"fills": []order{quote(104)}}
	case "trade_at_port":
		if !b.changed && b.price != 104 {
			b.changed = true
			b.port = obj{"fills": []order{quote(b.price)}}
			return link.ErrDeclined
		}
		if !slices.Equal(in.Fills, []order{quote(b.price)}) {
			b.t.Fatal("stale trade", in)
		}
		b.cash -= b.price
		b.cargo[1] += 5
		b.port = nil
		receipt["trades"] = in.Fills
	case "leave_port":
		b.port = nil
	default:
		b.t.Fatal("unexpected action", tool)
	}
	receipt["ship"], receipt["alias"], receipt["ship_id"] = "Pioneer", "Traveller", 1
	receipt["turns"], receipt["credits"], receipt["cargo"] = b.turns, b.cash, b.cargo
	receipt["revision"], receipt["sector"], receipt["port"] = fmt.Sprint(b.revision), b.sector, b.port
	receipt["holographic_scanner"], receipt["free_holds"], receipt["landed_planet"] = b.scanner, 20-b.cargo[1], 0
	return send(receipt)
}

func TestTradeWarsGuards(t *testing.T) {
	for _, tc := range []struct{ name, actions, recap string }{
		{"new price", "dock_at_port quote_port_trade trade_at_port trade_at_port", "185 credits"},
		{"too expensive", "dock_at_port quote_port_trade trade_at_port leave_port", "Declined"},
		{"cash reserve", "dock_at_port quote_port_trade leave_port", "Declined"},
		{"fuel reserve", "", "Cannot sell"},
		{"danger", "scan_adjacent_holographic autopilot", "Visited [84] in 3 turns"},
		{"short shift", "", "Insufficient turns"},
		{"short ship", "", "Insufficient turns"},
		{"busy", "", "busy"},
		{"wrong ship", "", "invalid visible state"},
		{"missing grant", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, p, o := seed(t)
			o.Heal, o.Game = false, "tradewars-go"
			p.Games = []string{o.Game}
			o.Trade = TradeOptions{Enabled: true, Ship: "Pioneer", To: 124, Quantity: 5, Commodity: 1, Cash: 100, MinPrice: 1, MaxPrice: 30}
			b := &marketBoard{fixture: base, sector: 124, cash: 300, cargo: []int{6, 0, 0}, price: 104, turns: 20}
			switch tc.name {
			case "new price":
				b.price = 115
			case "too expensive":
				b.price = 160
			case "cash reserve":
				o.Trade.Cash = 210
			case "fuel reserve":
				o.Trade.Fuel, o.Trade.Commodity = 3, 0
			case "danger", "short shift", "short ship":
				b.sector, b.scanner, b.danger = 218, true, true
				if tc.name == "short shift" {
					o.Turns = 7
				}
				if tc.name == "short ship" {
					b.turns = 7
				}
			case "busy":
				b.terminal = true
			case "wrong ship":
				o.Trade.Ship = "Other"
			case "missing grant":
				o.Trade.Enabled = false
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if (err == nil) != (tc.name == "new price") || strings.Join(b.actions, " ") != tc.actions || !strings.Contains(r.Recap, tc.recap) || r.Console.Pending {
				t.Fatalf("actions %v result %v error %v", b.actions, r, err)
			}
			if tc.name == "missing grant" || tc.name == "busy" {
				if len(b.reports) != 0 {
					t.Fatal("reported unplayed visit")
				}
				return
			}
			if len(b.reports) != 1 {
				t.Fatal("missing checkout")
			}
			raw, _ := json.Marshal(b.reports)
			for _, s := range []string{"Traveller", "Pioneer", "credits", "124", "Visited", "cargo"} {
				if strings.Contains(string(raw), s) {
					t.Fatal("leaked private data", string(raw))
				}
			}
			if tc.name == "danger" {
				book, err := notebook.Open(p, o.Game, o.Character)
				if err != nil {
					t.Fatal(err)
				}
				n, err := book.Read()
				if err != nil || !strings.Contains(n.Recaps, tc.recap) || !strings.Contains(n.State, "16 turns") || !strings.Contains(n.Goals, "Check sector") {
					t.Fatal(err, n)
				}
			}
		})
	}
}

func TestTradeRegistration(t *testing.T) {
	for _, test := range []string{"seat", "missing guard", "new line"} {
		t.Run(test, func(t *testing.T) {
			base, p, o := seed(t)
			o.Game, o.Create, o.Heal = "tradewars-go", true, false
			p.Games = []string{o.Game}
			o.Trade = TradeOptions{Enabled: true, Ship: "Pioneer", To: 124, Quantity: 1, MinPrice: 1, MaxPrice: 1}
			b := &marketBoard{fixture: base}
			if test == "new line" {
				o.Character = "Trader\nX"
			}
			if test == "seat" {
				b.seat = true
			}
			r, err := Play(t.Context(), b, p, o, nil)
			if test == "seat" && r.Console.Reason != console.Busy {
				t.Fatal(r)
			}
			if err == nil || r.Console.Steps != 0 || len(b.actions) != 0 || b.keys != "" || r.Console.Reason == console.Completed {
				t.Fatal(r, err)
			}
		})
	}
}
