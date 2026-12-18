package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pridkett/bbs-common/doorctx"
)

type samples []int64

// Nearest-rank quantiles. Keep regression ceilings loose enough for local
// scheduling jitter. Compare exact values with the recorded run as well.
func (s samples) report(t *testing.T, metric string, limit int64) {
	t.Helper()
	if len(s) == 0 {
		t.Fatal("no samples for", metric)
	}
	slices.Sort(s)
	p95 := s[(95*len(s)-1)/100]
	t.Logf("%s n=%d median=%d p95=%d max=%d", metric, len(s), s[(len(s)-1)/2], p95, s[len(s)-1])
	if p95 > limit {
		t.Errorf("%s p95 exceeds %d", metric, limit)
	}
}

func TestSharedPlay(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)
	for _, c := range []struct{ name, data, at string }{
		{"bg", os.Getenv("EXULTIMATE_DATA"), "1056,2144"},
		{"si", os.Getenv("EXULTIMATE_TEST_SI"), "620,2640"},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, profile := range []string{"ansi", "kitty", "headless"} {
				t.Run(profile, func(t *testing.T) {
					env := []string{
						"EXULTIMATE_DATA=" + c.data, "EXULTIMATE_WORLD_SOCKET=game.sock",
						"EXULTIMATE_OBSERVE_SOCKET=read.sock", "EXULTIMATE_AGENT_PLAY=1",
					}
					args := []string{"--observe-socket", "read.sock", "--at", c.at,
						"--no-opening", "--agent-play", "--save", "local.sav"}
					var trace observations
					var filter func(http.Handler) http.Handler
					if profile == "headless" {
						env = append(env, "EXULTIMATE_AGENT_PLAYER=1", "EXULTIMATE_AGENT_HEADLESS=1")
						args = append(args, "--agent-player", "1", "--agent-headless")
						filter = trace.filter
					} else {
						env = append(env, "EXULTIMATE_AGENT_ASSIST=1")
						args = append(args, "--agent-assist")
					}
					f := newFixtureWithFilter(t, "exultimate", filter, env...)
					f.startWorld(t, "game.sock", args...)
					f.setup(t)
					if profile == "headless" {
						trace.visit(t, f)
					} else {
						measurePair(t, f, profile)
					}
				})
			}
		})
	}
}

// Drive AgentTerm through its script pipe so the next command follows a
// real socket event. A fixed script delay would skew interruption timing.
func measurePair(t *testing.T, f *fixtureBoard, profile string) {
	const questions = 5
	interrupts := []string{"f3", "f3", "f3", "right"}
	var calls atomic.Int64
	service := make(chan time.Duration, questions)
	slow := make(chan struct{}, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		n := calls.Add(1)
		if n > questions {
			checkTaskRequest(t, r, f.token)
			select {
			case slow <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(3 * time.Second):
			}
			fmt.Fprint(w, `{"choices":[{"message":{"content":"YES"}}]}`)
			return
		}
		checkModelRequest(t, r, f.token, f.game.ID)
		time.Sleep(100 * time.Millisecond)
		service <- time.Since(start)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Try the gate."}}]}`)
	}))
	t.Cleanup(model.Close)
	f.startHelper(t, "North", model.URL)
	type event struct {
		op     string
		at     time.Time
		size   int
		bridge time.Duration
	}
	events := make(chan event, 32)
	f.observe = func(link *doorctx.CompanionLink) *doorctx.CompanionLink {
		// Sum local board socket round trips within each question,
		// including unanswered polls. Keep polling sleeps separate.
		var bridge time.Duration
		return f.meter(t, link, func(start time.Time, q doorctx.CompanionRequest, r doorctx.CompanionResponse) {
			op := q.Op
			if op == "ask" {
				bridge = 0
			}
			bridge += time.Since(start)
			if op == "poll" {
				if r.Answer == "" {
					return
				}
				if r.Answer != "Try the gate." || r.Task != nil {
					t.Error("unexpected answer")
				}
				op = "answer"
				start = time.Now()
			}
			raw, _ := json.Marshal(q.Context)
			if (op == "ask" || op == "task") && (q.Context == nil || q.Context.Panel != "world" || len(q.Context.Objects) == 0) {
				t.Error("expected visible scene")
			}
			if r.Error != "" {
				t.Error("bridge rejected", op)
			}
			select {
			case events <- event{op, start, len(raw), bridge}:
			default:
				t.Error("unexpected bridge traffic")
			}
		})
	}
	next := func(op string) event {
		t.Helper()
		select {
		case e := <-events:
			if e.op != op {
				t.Fatalf("expected %s, got %s", op, e.op)
			}
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("timeout waiting for", op)
		}
		return event{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := f.terminal(t, ctx, profile, "play", "--world", "game.sock")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			stdin.Close()
			cancel()
			cmd.Wait()
		}
	}()
	send := func(script string) {
		t.Helper()
		if _, err := fmt.Fprintln(stdin, script); err != nil {
			t.Fatal(err)
		}
	}
	if profile == "kitty" {
		send("wait-images 1")
	} else {
		send("sleep 1s")
	}
	send(`sleep 800ms
keys enter
sleep 400ms
keys enter
sleep 400ms
keys n
sleep 800ms
keys f2`)
	// Half-block terminals explicitly refuse sharing.
	if profile == "ansi" {
		send("wait Use F2 in the graphics view\nkeys right\nsleep 500ms\nkeys q\nsleep 300ms\nkeys y\nwait-exit")
		stdin.Close()
		if cmd.Wait() != nil || calls.Load() != 0 || len(events) > 0 {
			t.Fatal("ANSI fallback failed")
		}
		return
	}
	next("list")
	send("sleep 300ms\nkeys 1")
	next("invite")
	send("sleep 300ms\nkeys enter\ntype /ask draft-secret\nkeys esc")
	start := time.Now()
	req, in, out := f.requests.Load(), f.inBytes.Load(), f.outBytes.Load()
	time.Sleep(3500 * time.Millisecond)
	t.Logf("idle %.2fs requests=%d up=%d down=%d calls=%d", time.Since(start).Seconds(), f.requests.Load()-req, f.inBytes.Load()-in, f.outBytes.Load()-out, calls.Load())
	if calls.Load() != 0 || f.requests.Load() <= req || f.requests.Load()-req > 3 || f.outBytes.Load()-out > 4096 {
		t.Fatal("unexpected idle load")
	}
	var reply, modelMS, residual, scene, bridge samples
	start = time.Now()
	for range questions {
		send("keys enter\ntype /ask Where now?\nkeys enter")
		q := next("ask")
		a := next("answer")
		total := a.at.Sub(q.at)
		var duration time.Duration
		select {
		case duration = <-service:
		default:
			t.Fatal("answer without model service")
		}
		reply = append(reply, total.Milliseconds())
		residual = append(residual, (total - duration).Milliseconds())
		modelMS = append(modelMS, duration.Milliseconds())
		scene = append(scene, int64(q.size))
		bridge = append(bridge, a.bridge.Microseconds())
	}
	t.Logf("tips calls=%d calls/min=%.1f", calls.Load(), float64(calls.Load())/time.Since(start).Minutes())
	reply.report(t, "ask_ms", 3500)
	modelMS.report(t, "model_ms", 500)
	residual.report(t, "nonmodel_ms", 3300)
	scene.report(t, "scene_bytes", 1500)
	bridge.report(t, "bridge_us", 100000)
	var interrupt, dispatch samples
	start = time.Now()
	// Release the preceding key before the next task menu opens.
	for _, k := range interrupts {
		send("sleep 600ms\nkeys f3\nsleep 400ms\nkeys 1")
		consent := next("task")
		select {
		case <-slow:
		case <-time.After(6 * time.Second):
			t.Fatal("no slow model")
		}
		key := time.Now()
		send("keys " + k)
		stop := next("cancel")
		interrupt = append(interrupt, stop.at.Sub(consent.at).Milliseconds())
		dispatch = append(dispatch, stop.at.Sub(key).Microseconds())
		if stop.at.Sub(key) > time.Second || stop.at.Before(key) {
			t.Fatal("game did not interrupt a pending task promptly")
		}
	}
	t.Logf("tasks calls=%d calls/min=%.1f", calls.Load()-questions, float64(calls.Load()-questions)/time.Since(start).Minutes())
	interrupt.report(t, "consent_to_interrupt_ms", 3500)
	dispatch.report(t, "key_to_cancel_us", 500000)
	send("keys f2\nsleep 500ms\nkeys q\nsleep 300ms\nkeys y\nwait-exit")
	next("leave")
	stdin.Close()
	if cmd.Wait() != nil {
		t.Fatal("terminal failed")
	}
	if calls.Load() != questions+int64(len(interrupts)) || f.replies.Load() != questions {
		t.Fatal("unexpected inference or late reply")
	}
}

type observations struct {
	sync.Mutex
	sizes, elapsed samples
	invalid        bool
}

func (o *observations) filter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var q struct{ Params struct{ Name string } }
		json.Unmarshal(raw, &q)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		name := strings.TrimPrefix(q.Params.Name, "game_exultimate.")
		if name == q.Params.Name {
			name = strings.TrimPrefix(q.Params.Name, "exultimate_")
		}
		if name == q.Params.Name {
			next.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		start := time.Now()
		next.ServeHTTP(rec, r)
		elapsed := time.Since(start)
		var res struct {
			Result struct{ StructuredContent json.RawMessage }
		}
		json.Unmarshal(rec.Body.Bytes(), &res)
		o.Lock()
		if name == "look" {
			if len(res.Result.StructuredContent) == 0 {
				o.invalid = true
			}
			o.sizes = append(o.sizes, int64(len(res.Result.StructuredContent)))
			o.elapsed = append(o.elapsed, elapsed.Microseconds())
		}
		if name == "view" || bytes.Contains(rec.Body.Bytes(), []byte(`"png"`)) ||
			bytes.Contains(rec.Body.Bytes(), []byte("image/png")) {
			o.invalid = true
		}
		o.Unlock()
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
	})
}

func (o *observations) visit(t *testing.T, f *fixtureBoard) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected inference") }))
	defer model.Close()
	start := time.Now()
	cmd := f.companion(t, model.URL, "play", "-profile", "default", "-game", "exultimate",
		"-character", "Traveller", "-create", "-turns", "32",
		"-duration", "1m", "-deterministic", "-file")
	if err := cmd.Run(); err != nil {
		t.Fatal("headless failed", err)
	}
	o.Lock()
	defer o.Unlock()
	if o.invalid || f.reports.Load() != 1 {
		t.Fatal("image transfer or missing checkout")
	}
	t.Logf("visit_ms=%d calls=0", time.Since(start).Milliseconds())
	o.sizes.report(t, "look_bytes", 1500)
	o.elapsed.report(t, "look_us", 100000)
}
