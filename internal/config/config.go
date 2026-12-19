package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	BoardRef = "config:board"
	ModelRef = "config:model"
)

// Defaults keeps secrets out of command arguments and saved profiles.
// Read referenced credentials only when the corresponding client needs one.
type Defaults struct {
	AutoListen                              bool
	BoardURL, ModelURL, ModelName, ModelAPI string
	BoardKey, ModelKey                      Credential
}

type Credential struct {
	ref, env, url, effectiveURL, value, file, dir string
}

func Load() (Defaults, error) {
	path, err := Path()
	if err != nil {
		return Defaults{}, err
	}
	s, err := readSettings(path)
	if err != nil {
		return Defaults{}, err
	}
	dir := filepath.Dir(path)
	boardURL := setting("AFTERBAUD_MCP_URL", s.Board.URL)
	api := setting("COMPANION_MODEL_API", s.Model.API)
	modelURL, _ := ModelEndpoint(setting("COMPANION_MODEL_URL", s.Model.URL), api)
	// An API override can select another operation on a saved base URL.
	// A server override must never redirect that base's saved credential.
	savedURL, _ := ModelEndpoint(s.Model.URL, api)
	return Defaults{
		AutoListen: s.Dashboard.AutoListen,
		BoardURL:   boardURL,
		ModelURL:   modelURL,
		ModelAPI:   api,
		ModelName:  setting("COMPANION_MODEL", s.Model.Name),
		BoardKey: Credential{
			ref: BoardRef, env: "AFTERBAUD_MCP_TOKEN", url: s.Board.URL, effectiveURL: boardURL,
			value: s.Board.Token, file: s.Board.TokenFile, dir: dir,
		},
		ModelKey: Credential{
			ref: ModelRef, env: "COMPANION_MODEL_KEY", url: savedURL, effectiveURL: modelURL,
			value: s.Model.Key, file: s.Model.KeyFile, dir: dir,
		},
	}, nil
}

func setting(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return fallback
}

// Ref preserves environment-only bindings. A config binding continues to
// work after a temporary environment override is removed.
func (c Credential) Ref() string {
	if c.value != "" || c.file != "" {
		return c.ref
	}
	if c.ref == BoardRef || os.Getenv(c.env) != "" {
		return "env:" + c.env
	}
	return ""
}

func (c Credential) Resolve(endpoint string) (string, error) {
	value := os.Getenv(c.env)
	// Saved values belong to the TOML URL. A rotated environment key
	// belongs to the effective URL, even for named profiles.
	target := c.url
	if value != "" {
		target = c.effectiveURL
	}
	if target == "" || target != endpoint {
		return "", fmt.Errorf("%s credential needs a matching configured URL", c.ref)
	}
	if value == "" {
		value = c.value
		if c.file != "" {
			if value != "" {
				return "", fmt.Errorf("choose either an inline credential or a file for %s", c.ref)
			}
			var err error
			value, err = c.readFile()
			if err != nil {
				return "", err
			}
		}
	}
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("missing or invalid %s credential. Check %s or run companion config init", c.ref, c.env)
	}
	return value, nil
}

func (c Credential) readFile() (string, error) {
	path, err := expandHome(c.file)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.dir, path)
	}
	data, err := readPrivate(path)
	if err != nil {
		return "", fmt.Errorf("cannot read %s credential file (check path and chmod 600)", c.ref)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}
