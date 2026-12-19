package link

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/model"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise discovery, structured results, event waits and a concurrent change
// of mind with the same stateless HTTP transport as the board.
func TestAdvice(t *testing.T) {
	for _, scenario := range []string{"reply", "renamed", "planets", "shared-planets", "shared-changed", "repeated", "disconnect", "superseded", "read-only", "unsafe", "idle", "lost-receipt"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			game, prefix := "exultimate", "game_custom."
			shared := strings.HasPrefix(scenario, "shared-")
			if shared || scenario == "planets" || scenario == "repeated" {
				game, prefix = "kitty-planets", "planets_"
			}
			if scenario == "renamed" {
				game = "custom-space"
			}
			var reads, posts, requests, waits atomic.Int32
			server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			type obj = map[string]any
			tool := func(name string, run func(obj) obj) {
				spec := &mcp.Tool{Name: name}
				props := obj{}
				input := obj{"type": "object"}
				switch name {
				case prefix + "look":
					if game != "kitty-planets" {
						props = obj{"page": obj{"type": "integer"}, "since": obj{"type": "string"}, "grid": obj{"type": "boolean"}}
					}
				case prefix + "wait":
					input["required"] = []string{"since"}
					props = obj{"events": obj{"type": "array", "items": obj{"type": "string"}}, "since": obj{"type": "string"}, "timeout_ms": obj{"type": "integer"}}
					if game != "kitty-planets" {
						props["grid"] = obj{"type": "boolean"}
						input["required"] = []string{"since", "timeout_ms"}
					}
				case prefix + "advise":
					input["required"] = []string{"action_id", "expected_revision", "text"}
					props = obj{"action_id": obj{"type": "string"}, "expected_revision": obj{"type": "string"}, "text": obj{"type": "string"}}
				}
				input["properties"] = props
				spec.InputSchema = input
				mcp.AddTool(server, spec, func(_ context.Context, _ *mcp.CallToolRequest, in obj) (*mcp.CallToolResult, obj, error) {
					v := run(in)
					if v == nil {
						return &mcp.CallToolResult{IsError: true}, nil, nil
					}
					return nil, v, nil
				})
			}
			tool("afterbaud_get_permissions", func(obj) obj {
				rights := []string{"read", "write"}
				if scenario == "read-only" {
					rights = rights[:1]
				}
				return obj{"board_id": "board", "account_id": "player", "games": []Game{{ID: game, Prefix: prefix, Rights: rights}}}
			})
			tool("afterbaud_list_games", func(obj) obj {
				return obj{"games": []Game{{ID: game, Prefix: prefix}}}
			})
			tool(prefix+"look", func(obj) obj {
				n := reads.Add(1)
				switch n {
				case 1:
					return obj{"panel": "private", "revision": "1", "control": "human"}
				case 3:
					if scenario == "disconnect" {
						return nil
					}
					if scenario == "superseded" {
						return obj{"panel": "world", "revision": "3", "question": "something else", "control": "tips"}
					}
				}
				if scenario == "planets" || scenario == "shared-planets" {
					n = 3
				}
				return obj{"panel": "world", "revision": string(rune('0' + n)), "control": "tips", "question": "Where is the key?", "lines": []string{"SECRET_CHAT"}, "draft": "SECRET_DRAFT", "transcript": "SECRET_TRANSCRIPT", "objects": []obj{{"id": "SECRET_HANDLE", "name": "key", "east": 2}}}
			})
			tool(prefix+"wait", func(in obj) obj {
				n := waits.Add(1)
				if in["since"] != "1" {
					t.Error("lost wait cursor")
				}
				if scenario == "idle" && requests.Load() != 0 {
					t.Error("model request during idle wait")
				}
				if scenario == "idle" && n == 1 {
					return obj{"revision": "1", "unchanged": true}
				}
				return obj{"revision": "2", "base": "1", "question": "Where is the key?", "panel": "world", "control": "tips"}
			})
			tool(prefix+"advise", func(in obj) obj {
				posts.Add(1)
				if in["expected_revision"] != "3" || in["text"] != "Two tiles east." || in["action_id"] == nil {
					t.Error("wrong advice or revision")
				}
				if scenario == "lost-receipt" {
					return nil
				}
				return obj{"result": "advised", "action_id": in["action_id"]}
			})
			h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
			board := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer BOARD_KEY" {
					t.Error("board credential")
				}
				h.ServeHTTP(w, r)
			}))
			defer board.Close()
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				b, _ := io.ReadAll(r.Body)
				s := string(b)
				if game == "kitty-planets" && !strings.Contains(s, "Kitty Planets strategy") {
					t.Error("wrong game prompt")
				}
				if r.Header.Get("Authorization") != "Bearer MODEL_KEY" || strings.Contains(s, "SECRET") || strings.Contains(s, "BOARD_KEY") || !strings.Contains(s, "Where is the key?") || !strings.Contains(s, "east") || !strings.Contains(s, "model-42") {
					t.Error("wrong model data")
				}
				answer := "Two tiles east."
				if scenario == "unsafe" {
					answer = "/reset"
				}
				json.NewEncoder(w).Encode(obj{"choices": []obj{{"message": obj{"content": answer}}}})
			}))
			defer provider.Close()
			b, err := Connect(ctx, board.URL, "BOARD_KEY")
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			if ids := b.ListenGames(); scenario == "read-only" && len(ids) != 0 || scenario != "read-only" && (len(ids) != 1 || ids[0] != game) {
				t.Fatal("unexpected listener choices", ids)
			}
			if rows := b.Catalog(); len(rows) != 1 || !strings.Contains(rows[0], "advice tools") {
				t.Fatal(rows)
			}
			t.Setenv("COMPANION_CONFIG", "")
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("COMPANION_MODELS", "")
			t.Setenv("COMPANION_MODEL_URL", provider.URL)
			t.Setenv("COMPANION_MODEL_KEY", "MODEL_KEY")
			t.Setenv("COMPANION_MODEL", "model-42")
			router, err := model.Load("")
			if err != nil {
				t.Fatal(err)
			}
			if shared {
				h := &Helper{}
				b.planetQuestion(ctx, h, router, game)
				if requests.Load() != 0 {
					t.Fatal("idle model call")
				}
				b.planetQuestion(ctx, h, router, game)
				if scenario == "shared-planets" {
					b.planetQuestion(ctx, h, router, game)
					if posts.Load() != 1 {
						t.Fatal("missing or repeated advice")
					}
				} else if posts.Load() != 0 {
					t.Fatal("answered a replaced question")
				}
				if requests.Load() != 1 {
					t.Fatal("wrong number of model calls")
				}
				return
			}
			err = b.Listen(ctx, game, router, 1, func(string) {})
			success := scenario == "renamed" || scenario == "planets" || scenario == "reply" || scenario == "idle"
			if (err == nil) != (success || scenario == "superseded" || scenario == "repeated") {
				t.Fatalf("unexpected outcome %v", err)
			}
			if scenario == "read-only" {
				if reads.Load()+requests.Load()+posts.Load() != 0 {
					t.Fatal("ungranted access")
				}
				return
			}
			if requests.Load() != 1 {
				t.Fatalf("%d model calls", requests.Load())
			}
			if scenario == "idle" && waits.Load() != 2 {
				t.Fatal("idle wait")
			}
			want := int32(0)
			if success || scenario == "lost-receipt" {
				want = 1
			}
			if posts.Load() != want {
				t.Fatalf("%d posts, wanted %d", posts.Load(), want)
			}
		})
	}
}
func TestEndpoint(t *testing.T) {
	for _, u := range []string{"http://board.example/mcp", "https://user:secret@example.com", "ftp://127.0.0.1", "https://example.com?token=x"} {
		if _, err := client(u, ""); err == nil {
			t.Errorf("accepted %q", u)
		}
	}
}

func TestExplicitGame(t *testing.T) {
	b := Board{games: []Game{{ID: "kitty-planets", Prefix: "planets_", Rights: []string{"write"}}}, tools: map[string]bool{"planets_look": true, "planets_wait": true, "planets_advise": true}}
	for _, id := range []string{"exultimate", "unknown"} {
		if _, err := b.advisor(id); err == nil {
			t.Fatal("accepted mismatched game", id)
		}
	}
	b.selected = []string{"exultimate"}
	if _, err := b.advisor("kitty-planets"); err == nil {
		t.Fatal("profile disabled game")
	}
	b.selected = nil
	delete(b.tools, "planets_wait")
	if _, err := b.advisor("kitty-planets"); err == nil {
		t.Fatal("missing wait")
	}
}
