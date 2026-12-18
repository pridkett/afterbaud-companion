package main

import (
	"github.com/pridkett/doorgames-common/doormcp"
	"github.com/pridkett/exultimate/internal/frame"
	"github.com/pridkett/exultimate/internal/netplay"
	"github.com/pridkett/exultimate/internal/worldsrc"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestCompanionWorker(t *testing.T) {
	for _, which := range []string{"trinsic", "expired", "same", "other", "terminal"} {
		t.Run(which, func(t *testing.T) {
			c, cfg, caller := headlessWorld(t, worldOptions{realms: "off"})
			server := workerTools(cfg.Socket, true, "", false)
			addSessionTools(server, cfg.Socket)
			caller.Alias = "Traveller"
			enc, e := caller.Encode()
			if e != nil {
				t.Fatal(e)
			}
			handler := doormcp.BrokerHandler(server, cfg.World)
			web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Set(doormcp.CallerHeader, enc)
				handler.ServeHTTP(w, r)
			}))
			defer web.Close()
			b := c.hosts[0].broker
			var before worldsrc.CallerStatus
			var human netplay.View
			var mu sync.Mutex
			get := func() worldsrc.CallerStatus {
				for _, p := range c.maps[0].OperatorStatus().Callers {
					if p.Account == 23 {
						return p
					}
				}
				t.Error("human not found")
				return worldsrc.CallerStatus{}
			}
			switch which {
			case "same", "other":
				if which == "other" {
					caller.Grant = "someoneelse"
				}
				var tok sessionToken
				if e := queryWorld(t.Context(), cfg.Socket, caller, observationRequest{Tool: "join_fresh"}, 3*time.Second, &tok); e != nil {
					t.Fatal(e)
				}
			case "terminal":
				v, e := c.Enter(netplay.Hello{PlayerID: 17, BoardID: cfg.Board, InstallationID: cfg.World, Agent: true, Size: frame.Size{W: 320, H: 200}})
				if e != nil {
					t.Fatal(e)
				}
				defer v.Leave()
			}
			control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch which {
				case "trinsic":
					v, e := c.Enter(netplay.Hello{PlayerID: 23, Name: "Ann", Size: frame.Size{W: 320, H: 200}})
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					human = v
					before = get()
				case "expired":
					b.mu.Lock()
					b.live.expires = time.Now()
					b.mu.Unlock()
				default:
					t.Error("stole seat")
					w.WriteHeader(400)
				}
			}))
			defer control.Close()
			cmd := exec.Command(os.Getenv("HEADLESS_TEST_CLIENT"), "-test.v", "-test.run=TestExLive")
			cmd.Env = append(os.Environ(), "WORKER="+web.URL, "CONTROL="+control.URL, "CASE="+which)
			out, e := cmd.CombinedOutput()
			t.Log(string(out))
			if e != nil {
				t.Error(e)
			}
			mu.Lock()
			defer mu.Unlock()
			if human != nil {
				defer human.Leave()
				if get() != before {
					t.Error("human changed")
				} else {
					t.Log("second caller unchanged")
				}
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if (b.live != nil) != (which == "same" || which == "other") {
				t.Fatal("bad lease outcome")
			}
		})
	}
}
