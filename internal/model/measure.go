package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// Measurement describes one fictional test. No live scene, key or model
// answer is retained. Missing token counts and rates stay unknown.
type Measurement struct {
	Elapsed      time.Duration
	Usage        Usage
	EstimatedUSD *float64
	Matched      bool
}

func (r *Router) Check(ctx context.Context, task Task) error {
	_, err := r.Measure(ctx, task)
	return err
}

// Measure uses a shallow copy so concurrent callers share only the usual
// route budgets, never another request's observations.
func (r Router) Measure(ctx context.Context, task Task) (Measurement, error) {
	var m Measurement
	p := r.routes[task]
	if p == nil {
		return m, errors.New("no profile configured for this model task")
	}
	r.synthetic = true
	r.observe = func(u Usage) {
		m.Usage = u
		if price := p.Price; price != nil && u.Input != nil && u.Output != nil {
			inputRate, outputRate := *price.Input, *price.Output
			estimate := (float64(*u.Input)*inputRate + float64(*u.Output)*outputRate) / 1e6
			m.EstimatedUSD = &estimate
		}
	}
	start := time.Now()
	var answer string
	var err error
	switch task {
	case Hints:
		answer, err = r.Hint(ctx, Scene{Question: "Where is the lantern?", Panel: "world", Objects: []Object{{Name: "lantern", East: 2}}})
		words := answerWords(answer)
		m.Matched = words["east"] && (words["2"] || words["two"])
	case Planning:
		answer, err = r.Plan(ctx, Turn{Game: "sample", Goal: "Rest", Options: []string{"wait", "sprint"}})
		m.Matched = answer == "wait"
	case Summaries:
		answer, err = r.Summary(ctx, Stats{Game: "sample", Outcome: "finished", Turns: 2, Actions: 1})
		words := answerWords(answer)
		m.Matched = words["finished"] && (words["2"] || words["two"]) && (words["1"] || words["one"])
	}
	m.Elapsed = time.Since(start)
	return m, err
}

func answerWords(answer string) map[string]bool {
	words := make(map[string]bool)
	for _, word := range strings.FieldsFunc(strings.ToLower(answer), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		words[word] = true
	}
	return words
}

// replay handles the complete request in memory. It has no backing network
// transport, configuration lookup or access to credentials.
type replay string

func (body replay) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

// Synthetic usage and prices demonstrate the arithmetic only.
func Replay(ctx context.Context, api string, task Task) (Measurement, error) {
	input, output := 1.0, 3.0
	p := Profile{API: api, Endpoint: "https://fixture.invalid", Model: "fixture", Timeout: "5s", ContextBytes: 4096, MaxTokens: 100, CallBudget: 1, Price: &Price{&input, &output}}
	r, err := New(Config{Profiles: map[string]Profile{"fixture": p}, Tasks: map[Task]string{task: "fixture"}})
	if err != nil {
		return Measurement{}, err
	}
	r.transport = fixtures[api][task]
	return r.Measure(ctx, task)
}

var fixtures = map[string]map[Task]replay{
	"chat": {
		Hints:     `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Two steps east."}}],"usage":{"prompt_tokens":105,"completion_tokens":4}}`,
		Planning:  `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"0"}}],"usage":{"prompt_tokens":67,"completion_tokens":1}}`,
		Summaries: `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Finished in 2 turns with 1 action."}}],"usage":{"prompt_tokens":73,"completion_tokens":10}}`,
	},
	"messages": {
		Hints:     `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Two steps east."}],"usage":{"input_tokens":110,"output_tokens":4}}`,
		Planning:  `{"type":"message","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"choose_option","input":{"index":0}}],"usage":{"input_tokens":150,"output_tokens":22}}`,
		Summaries: `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Finished in 2 turns with 1 action."}],"usage":{"input_tokens":78,"output_tokens":10}}`,
	},
	"responses": {
		Hints:     `{"status":"completed","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"Two steps east."}]}],"usage":{"input_tokens":109,"output_tokens":4}}`,
		Planning:  `{"status":"completed","output":[{"type":"function_call","status":"completed","name":"choose_option","arguments":"{\"index\":0}"}],"usage":{"input_tokens":146,"output_tokens":16}}`,
		Summaries: `{"status":"completed","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"Finished in 2 turns with 1 action."}]}],"usage":{"input_tokens":77,"output_tokens":10}}`,
	},
}
