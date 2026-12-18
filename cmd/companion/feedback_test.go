package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afterbaud-companion/internal/feedback"
	"afterbaud-companion/internal/link"
	"afterbaud-companion/internal/profile"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type activityObject = map[string]any

// The SysOp path exercises real streamable HTTP, including bearer
// authentication and the HTTP status hidden by the tool API.
func activityBoard(t *testing.T, read func(activityObject) (activityObject, error)) {
	t.Helper()
	type obj = activityObject
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(config, "afterbaud-companion")); !os.IsNotExist(err) {
			t.Error("created player storage")
		}
	})
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "afterbaud_get_permissions"}, func(_ context.Context, r *mcp.CallToolRequest, _ obj) (*mcp.CallToolResult, obj, error) {
		worlds := []link.Game{{ID: "@board", Rights: []string{"admin-read"}}}
		switch r.Extra.Header.Get("Authorization") {
		case "Bearer fixture-sysop":
		case "Bearer fixture-player":
			worlds = []link.Game{{ID: "pit", Rights: []string{"read"}}}
		case "Bearer fixture-writer":
			worlds[0].Rights = append(worlds[0].Rights, "admin-write")
		case "Bearer fixture-mixed":
			worlds = append(worlds, link.Game{ID: "@inbox", Rights: []string{"read"}})
		default:
			t.Error("unexpected credential")
		}
		return nil, obj{"board_id": "board", "account_id": "account", "games": worlds}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "afterbaud_get_agent_activity"}, func(_ context.Context, _ *mcp.CallToolRequest, args obj) (*mcp.CallToolResult, obj, error) {
		out, err := read(args)
		return nil, out, err
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	var limited atomic.Bool
	var until atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer fixture-sysop" && !limited.Swap(true) {
			until.Store(time.Now().Add(time.Second).UnixNano())
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(529)
			return
		}
		if time.Now().UnixNano() < until.Load() {
			t.Error("ignored Retry-After")
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("AFTERBAUD_SYSOP_URL", srv.URL)
	t.Setenv("AFTERBAUD_SYSOP_TOKEN", "fixture-sysop")
	t.Setenv("COMPANION_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
}

func TestFeedbackDeniedBeforeActivity(t *testing.T) {
	activityBoard(t, func(activityObject) (activityObject, error) {
		t.Error("read aggregate without exclusive admin-read")
		return nil, errors.New("declined")
	})
	root := filepath.Join(t.TempDir(), "private")
	for _, name := range []string{"player", "writer", "mixed"} {
		t.Setenv("AFTERBAUD_SYSOP_TOKEN", "fixture-"+name)
		if err := run(t.Context(), []string{"feedback", "fetch", "-root", root}); !errors.Is(err, link.ErrSysOpGrant) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	t.Setenv("AFTERBAUD_SYSOP_TOKEN", "")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "fixture-player")
	if err := run(t.Context(), []string{"feedback", "fetch", "-root", root}); err == nil {
		t.Fatal("used player environment")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("created storage for rejected key")
	}
	t.Setenv("AFTERBAUD_SYSOP_TOKEN", "fixture-sysop")
	ref := "env:AFTERBAUD_SYSOP_TOKEN"
	if _, err := profile.Secret(t.Context(), ref); err == nil || profile.ValidateBoardRef(ref) == nil {
		t.Fatal("player or model could load operator key")
	}
}

func TestFeedbackCollection(t *testing.T) {
	type obj = activityObject
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	for stamp, flag := range map[string]string{"20260128": "true", "20260130": "true", "20260131": "false"} {
		if err := os.WriteFile(filepath.Join(root, "FEEDBACK_"+stamp+".md"), []byte("<!-- feedback-meta: complete="+flag+" -->\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var probe, ranges, failed atomic.Int32
	activityBoard(t, func(args obj) (obj, error) {
		switch {
		case len(args) == 0:
			probe.Add(1)
			return obj{"day": "2026-02-01", "games": []obj{}}, nil
		case len(args) == 2 && args["start_day"] == "2026-01-29" && args["end_day"] == "2026-02-01":
			ranges.Add(1)
			return obj{"days": []obj{
				{"day": "2026-01-29", "games": []obj{}},
				{"day": "2026-01-30", "games": []obj{}},
				{"day": "2026-01-31", "games": []obj{{"game": "pit", "player": "private-alias", "status": "finished", "reports": []obj{
					{"reported_at": "2026-01-31T23:59:59Z", "status": "finished", "summary": "private-summary", "turns_remaining": 0},
				}}}},
				{"day": "2026-02-01", "games": nil},
			}, "announcements": []obj{{"at": "2026-02-01T00:00:01Z", "message": "private-fix"}}}, nil
		case len(args) == 1 && args["day"] == "2026-02-01":
			failed.Add(1)
			return nil, errors.New("private-board-error")
		default:
			t.Errorf("unexpected activity args %v", args)
			return nil, errors.New("unexpected args")
		}
	})
	var out bytes.Buffer
	err := dispatch(t.Context(), []string{"feedback", "fetch", "-root", root}, display{Writer: &out, width: 80})
	if err == nil || probe.Load() != 1 || ranges.Load() != 1 || failed.Load() != 2 {
		t.Fatalf("calls %d %d %d, %v", probe.Load(), ranges.Load(), failed.Load(), err)
	}
	if !strings.Contains(out.String(), "2026-01-29 quiet") || !strings.Contains(out.String(), "Failed 2026-02-01") || strings.Contains(fmt.Sprint(&out, err), "private-") {
		t.Fatalf("unexpected diagnostics: %s %v", out.String(), err)
	}
	b, err := feedback.Load(root)
	if err != nil || b.Today != "2026-02-01" || b.FirstRun || !slices.Equal(b.Failed, []string{"2026-02-01"}) || len(b.Days) != 2 || b.Days[0].Day != "2026-01-29" || b.Days[1].Day != "2026-01-31" || len(b.Announcements) != 1 {
		t.Fatalf("batch %+v: %v", b, err)
	}
	r := b.Days[1].Games[0].Reports[0]
	if r.Summary != "private-summary" || r.Feedback != "" || r.Turns == nil || *r.Turns != 0 {
		t.Fatal("lost checkout without feedback")
	}
	if _, err := os.Stat(filepath.Join(root, "FEEDBACK_20260201.md")); !os.IsNotExist(err) {
		t.Fatal("completed a failed date")
	}
}
