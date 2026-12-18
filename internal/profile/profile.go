// Package profile stores player settings and resolves credentials on demand.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"afterbaud-companion/internal/config"
)

type Profile struct {
	Endpoint  string   `json:"endpoint"`
	BoardID   string   `json:"board_id"`
	AccountID string   `json:"account_id"`
	KeyRef    string   `json:"key_ref"`
	Games     []string `json:"games"`
}

func ValidateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(endpoint, "#") {
		return errors.New("provide an absolute endpoint without credentials, query or fragment")
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return errors.New("use HTTPS or local loopback HTTP")
	}
	return nil
}

var validName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
var validRef = regexp.MustCompile(`^(env:[a-zA-Z_][a-zA-Z0-9_]*|keychain:[a-zA-Z0-9_][a-zA-Z0-9_.-]*)$`)

func ValidateBoardRef(ref string) error {
	if ref == config.BoardRef || (strings.HasPrefix(ref, "saved:") && validName.MatchString(strings.TrimPrefix(ref, "saved:"))) {
		return nil
	}
	_, name, _ := strings.Cut(ref, ":")
	if ref == "env:AFTERBAUD_SYSOP_TOKEN" || !validRef.MatchString(ref) || strings.HasPrefix(name, "COMPANION_MODEL_KEY") {
		return errors.New("use a board credential reference like env:AFTERBAUD_MCP_TOKEN or keychain:board")
	}
	return nil
}

// EndpointSecret resolves config references only for their intended URL.
// Existing explicit environment and keychain references stay independent.
func EndpointSecret(ctx context.Context, ref, endpoint string) (string, error) {
	if name, ok := strings.CutPrefix(ref, "saved:"); ok {
		return config.PlayerKey(name, endpoint)
	}
	if ref != config.BoardRef && ref != config.ModelRef {
		return Secret(ctx, ref)
	}
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	if ref == config.BoardRef {
		return cfg.BoardKey.Resolve(endpoint)
	}
	key, err := cfg.ModelKey.Resolve(endpoint)
	if err != nil {
		return "", err
	}
	// Offline model checks have no active board connection to catch reuse.
	if boardKey, err := cfg.BoardKey.Resolve(cfg.BoardURL); err == nil && key == boardKey {
		return "", errors.New("use a separate model credential")
	}
	return key, nil
}

// Secret reads an existing entry. Only service and account names reach argv.
// Neither command output nor underlying lookup errors belong in diagnostics.
func Secret(ctx context.Context, ref string) (string, error) {
	if ref == "env:AFTERBAUD_SYSOP_TOKEN" || !validRef.MatchString(ref) {
		return "", errors.New("expected env:NAME or keychain:NAME")
	}
	kind, name, _ := strings.Cut(ref, ":")
	var value string
	if kind == "env" {
		value = os.Getenv(name)
	} else {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", "afterbaud-companion", "-a", name, "-w")
		case "linux":
			cmd = exec.CommandContext(ctx, "secret-tool", "lookup", "service", "afterbaud-companion", "account", name)
		default:
			return "", errors.New("use an environment credential on this platform")
		}
		if out, err := cmd.Output(); err == nil {
			value = strings.TrimRight(string(out), "\r\n")
		}
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("credential unavailable or invalid. Check your environment or credential store")
	}
	return value, nil
}

func Dir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "afterbaud-companion")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("need a private afterbaud-companion config directory (0700)")
	}
	return dir, nil
}

// Names lists saved profiles in filename order without resolving credentials.
func Names() ([]string, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, file := range files {
		name, ok := strings.CutPrefix(file.Name(), "board-")
		if !ok || !file.Type().IsRegular() {
			continue
		}
		if name, ok = strings.CutSuffix(name, ".json"); ok && validName.MatchString(name) {
			names = append(names, name)
		}
	}
	return names, nil
}

func path(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", errors.New("choose a short profile name containing letters, digits, dots, _ or -")
	}
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "board-"+name+".json"), nil
}

func (p Profile) Validate() error {
	if err := ValidateEndpoint(p.Endpoint); err != nil {
		return err
	}
	if err := ValidateBoardRef(p.KeyRef); err != nil {
		return err
	}
	if strings.TrimSpace(p.BoardID) == "" || strings.TrimSpace(p.AccountID) == "" {
		return errors.New("profile requires verified board and account identities")
	}
	if len(p.Games) == 0 {
		return errors.New("enable at least one installation")
	}
	seen := map[string]bool{}
	for _, id := range p.Games {
		if strings.TrimSpace(id) == "" || strings.HasPrefix(id, "@") || seen[id] {
			return errors.New("invalid or duplicate installation ID")
		}
		seen[id] = true
	}
	return nil
}

func Load(name string) (Profile, error) {
	file, err := path(name)
	if err != nil {
		return Profile{}, err
	}
	info, err := os.Lstat(file)
	if err != nil {
		return Profile{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return Profile{}, errors.New("need a private profile file (0600)")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if json.Unmarshal(data, &p) != nil {
		return Profile{}, errors.New("invalid profile JSON")
	}
	return p, p.Validate()
}

// Create publishes only a complete file and never rebinds an existing name.
func Create(name string, p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	file, err := path(name)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(p)
	if err := tmp.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if err = os.Link(tmp.Name(), file); errors.Is(err, os.ErrExist) {
		return errors.New("profile exists. Use a new name for a different board, account or selection")
	}
	return err
}
