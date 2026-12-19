// Package model sends task-specific projections to explicitly selected model
// endpoints. It has no board client, transcript, history or tool dispatcher.
package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/profile"
)

type Task string

const (
	Hints     Task = "hints"
	Planning  Task = "planning"
	Summaries Task = "summaries"
)

type Price struct {
	Input  *float64 `json:"input"`
	Output *float64 `json:"output"`
}

type Profile struct {
	API          string `json:"api,omitempty"`
	Price        *Price `json:"usd_per_million,omitempty"`
	Endpoint     string `json:"endpoint"`
	Model        string `json:"model"`
	KeyRef       string `json:"key_ref,omitempty"`
	Timeout      string `json:"timeout"`
	ContextBytes int    `json:"context_bytes"`
	MaxTokens    int    `json:"max_tokens"`
	CallBudget   int    `json:"call_budget"`
}

type Config struct {
	Profiles map[string]Profile `json:"profiles"`
	Tasks    map[Task]string    `json:"tasks"`
}

// A Router owns a run's budgets. Routes sharing a profile share one counter.
type Router struct {
	profiles     map[string]*route
	routes       map[Task]*route
	transport    http.RoundTripper
	observe      func(Usage)
	synthetic    bool
	usesBoardKey func(string) bool
}

type route struct {
	Profile
	name    string
	timeout time.Duration
	mu      sync.Mutex
	left    int
	used    int
}

var (
	namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	keyPattern  = regexp.MustCompile(`^(env|keychain):COMPANION_MODEL_KEY(_[A-Za-z0-9_]+)?$`)
	ErrNoModel  = errors.New("no model configured. Run companion init to set up a model")
	ErrBudget   = errors.New("model call budget exhausted")
)

// ValidateProvider checks the endpoint, API and authentication without a request.
func (p Profile) ValidateProvider() error {
	if err := profile.ValidateEndpoint(p.Endpoint); err != nil {
		return err
	}
	u, _ := url.Parse(p.Endpoint)
	switch strings.ToLower(u.Hostname()) {
	case "api.anthropic.com":
		if p.API == "responses" || p.KeyRef == "" {
			return errors.New("Anthropic requires chat or messages and a dedicated model credential")
		}
	case "api.openai.com":
		if p.API == "messages" || p.KeyRef == "" {
			return errors.New("OpenAI requires chat or responses and a dedicated model credential")
		}
	}
	return nil
}

func ValidID(id string) bool {
	return id != "" && strings.IndexFunc(id, unicode.IsSpace) < 0 && printable(id)
}

func New(cfg Config) (*Router, error) {
	profiles := make(map[string]*route)
	for name, p := range cfg.Profiles {
		if !namePattern.MatchString(name) || !ValidID(p.Model) || !printable(p.Endpoint) {
			return nil, errors.New("invalid profile name, model ID or endpoint")
		}
		if p.KeyRef != "" && p.KeyRef != config.ModelRef && !keyPattern.MatchString(p.KeyRef) {
			return nil, errors.New("use config:model, env:COMPANION_MODEL_KEY or a named COMPANION_MODEL_KEY_* credential")
		}
		p.Endpoint, p.API = config.ModelEndpoint(p.Endpoint, p.API)
		if p.API != "chat" && p.API != "messages" && p.API != "responses" {
			return nil, errors.New("use model api chat, messages or responses")
		}
		if pathAPI := config.EndpointAPI(p.Endpoint); pathAPI != "" && pathAPI != p.API {
			return nil, fmt.Errorf("URL selects %s but API is %s. Use the server base URL or select %s", pathAPI, p.API, pathAPI)
		}
		if err := p.ValidateProvider(); err != nil {
			return nil, err
		}
		if price := p.Price; price != nil && (price.Input == nil || price.Output == nil || *price.Input < 0 || *price.Output < 0) {
			return nil, errors.New("usd_per_million requires nonnegative input and output rates")
		}
		timeout, err := time.ParseDuration(p.Timeout)
		if err != nil || timeout <= 0 || p.ContextBytes < 1 || p.MaxTokens < 1 || p.CallBudget < 1 {
			return nil, errors.New("provide a positive timeout, context_bytes, max_tokens and call_budget")
		}
		profiles[name] = &route{Profile: p, name: name, timeout: timeout, left: p.CallBudget}
	}
	r := &Router{profiles: profiles, routes: make(map[Task]*route)}
	if len(cfg.Tasks) == 0 {
		return nil, errors.New("configure at least one model task")
	}
	for task, name := range cfg.Tasks {
		if (task != Hints && task != Planning && task != Summaries) || profiles[name] == nil {
			return nil, errors.New("unknown model task or profile")
		}
		r.routes[task] = profiles[name]
	}
	return r, nil
}

// Load never falls back to another provider on an invalid or incomplete file.
func Load(path string) (*Router, error) {
	return LoadForListen(path, 0)
}

// LoadForListen preserves the explicit -limit when using default settings.
// A named profile's configured budget can never be increased by a flag.
func LoadForListen(path string, legacyLimit int) (*Router, error) {
	if path == "" {
		path = os.Getenv("COMPANION_MODELS")
	}
	if path == "" {
		defaults, err := config.Load()
		if err != nil {
			return nil, err
		}
		if defaults.ModelURL == "" && defaults.ModelName == "" && defaults.ModelKey.Ref() == "" && defaults.ModelAPI == "" {
			return nil, ErrNoModel
		}
		if defaults.ModelURL == "" || defaults.ModelName == "" {
			return nil, errors.New("missing model server or model ID. Run companion init with your player profile to set up a model")
		}
		p := Profile{
			Endpoint: defaults.ModelURL, API: defaults.ModelAPI, Model: defaults.ModelName, KeyRef: defaults.ModelKey.Ref(),
			Timeout: "30s", ContextBytes: 64 << 10, MaxTokens: 100, CallBudget: max(1, legacyLimit),
		}
		// Setup selects a shared model. Daily play also limits calls across
		// the whole invocation. Explicit JSON files keep their own task map.
		r, err := New(Config{Profiles: map[string]Profile{"default": p}, Tasks: map[Task]string{Hints: "default", Planning: "default"}})
		if err == nil && legacyLimit == 0 {
			r.routes[Hints].left = -1
		}
		return r, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read model configuration")
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid model configuration")
	}
	return New(cfg)
}

func (r *Router) Remaining(task Task) int {
	p := r.routes[task]
	return p.remaining()
}

// Calls counts reservations even when the profile has no lifetime cap.
// A listener can have a separate, shorter limit for its own run.
func (r *Router) Calls(task Task) int {
	p := r.routes[task]
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.used
}

func (p *route) remaining() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.left
}

func (p *route) reserve() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.left == 0 {
		return ErrBudget
	}
	p.used++
	if p.left > 0 {
		p.left--
	}
	return nil
}

// CheckTarget reports the same resolved destination used for the HTTP request.
func (r *Router) CheckTarget(task Task) (string, error) {
	p := r.routes[task]
	if p == nil {
		return "", errors.New("no profile configured for this model task")
	}
	return fmt.Sprintf("POST %s  (%s, %s)", p.Endpoint, p.Model, p.API), nil
}

func (r *Router) Describe(task Task) (string, error) {
	p := r.routes[task]
	if p == nil {
		return "", errors.New("no profile configured for this model task")
	}
	var fields string
	switch task {
	case Hints:
		fields = "submitted question, panel, live player counters, visible objects and available read-only game tool results (including saved player stats and rules)"
	case Planning:
		fields = "game, goal, numeric stats, available options and, for daily play, game guide and character preferences including the story by default"
	case Summaries:
		fields = "game, outcome, turn and action counts"
	}
	auth := "no credential"
	if p.KeyRef != "" {
		auth = "model bearer credential"
		if p.API == "messages" {
			auth = "model x-api-key"
		}
	}
	budget := fmt.Sprintf("%d calls left", r.Remaining(task))
	if r.Remaining(task) < 0 {
		budget = "No call limit"
		if task == Planning {
			budget = "Daily play has no call cap unless you set --calls"
		}
	}
	return fmt.Sprintf("%s via %s (%s, %s) at %s, %s. %s. Live input includes %s.", task, p.name, p.Model, p.API, p.Endpoint, auth, budget, fields), nil
}

// Choice contains public model labels only. Never put a URL, key reference
// or live request on the service socket.
type Choice struct {
	Name, Model   string
	Local, Active bool
	Left          int
}

func (r *Router) Choices() []Choice {
	var choices []Choice
	for name, p := range r.profiles {
		u, _ := url.Parse(p.Endpoint)
		local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
		choices = append(choices, Choice{name, p.Model, local, p == r.routes[Hints], p.remaining()})
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Name < choices[j].Name })
	return choices
}

func (r *Router) CanSelectHints(name string) bool {
	p := r.profiles[name]
	return p != nil && p != r.routes[Hints] && p.remaining() != 0
}

// SelectHints is called by the controller only after joining the worker.
// Keep every original counter, including when switching back.
func (r *Router) SelectHints(name string) bool {
	if !r.CanSelectHints(name) {
		return false
	}
	r.routes[Hints] = r.profiles[name]
	return true
}
