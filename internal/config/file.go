// Package config supplies Companion's per-user defaults. Like mediagen, it
// uses XDG paths even on macOS and never searches the working directory.
package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const template = `# Afterbaud Companion. Environment variables override these defaults.
# Keep this file private (chmod 600). Uncomment settings as needed.
# Use HTTPS outside loopback. Choose an inline credential OR a private file.
# Relative credential paths are relative to this file.

[dashboard]
# Set to false to wait for Enter before listening.
# auto_listen = true

[board]
# url = "http://127.0.0.1:8080/mcp"
# token = ""
# token_file = "board.token"

[model]
# url = "http://127.0.0.1:8081"
# api = "chat"  # chat, responses or messages
# name = "your-installed-model-id"
# key = ""
# key_file = "model.key"
`

func expandHome(path string) (string, error) {
	if !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[2:]), nil
}

func Path() (string, error) {
	if file := strings.TrimSpace(os.Getenv("COMPANION_CONFIG")); file != "" {
		return expandHome(file)
	}
	return userPath("config.toml")
}

func userPath(file string) (string, error) {
	root := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if !filepath.IsAbs(root) {
		root = "~/.config"
	}
	return expandHome(filepath.Join(root, "afterbaud-companion", file))
}

// Init publishes only a complete template. Never follow a destination
// symlink or truncate a file another process may have just created.
func Init(path string, force bool) error {
	err := writePrivate(path, template, force)
	if errors.Is(err, os.ErrExist) {
		return errors.New("configuration already exists. Edit it or use config init --force to replace it")
	}
	return err
}

func writePrivate(path, contents string, force bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(contents)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if force {
		return os.Rename(f.Name(), path)
	}
	err = os.Link(f.Name(), path)
	if errors.Is(err, os.ErrExist) {
		return os.ErrExist
	}
	return err
}

func readPrivate(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("expected a private regular file (chmod 600)")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) || current.Mode().Perm()&0077 != 0 {
		return nil, errors.New("file changed while opening")
	}
	return io.ReadAll(f)
}

type settings struct {
	Dashboard struct {
		AutoListen bool `toml:"auto_listen"`
	} `toml:"dashboard"`
	Board struct {
		URL       string `toml:"url,omitempty"`
		Token     string `toml:"token,omitempty"`
		TokenFile string `toml:"token_file,omitempty"`
	} `toml:"board"`
	Model struct {
		API     string `toml:"api,omitempty"`
		URL     string `toml:"url,omitempty"`
		Name    string `toml:"name,omitempty"`
		Key     string `toml:"key,omitempty"`
		KeyFile string `toml:"key_file,omitempty"`
	} `toml:"model"`
}

func readSettings(path string) (settings, error) {
	var s settings
	s.Dashboard.AutoListen = true
	data, err := readPrivate(path)
	if errors.Is(err, os.ErrNotExist) && strings.TrimSpace(os.Getenv("COMPANION_CONFIG")) == "" {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("cannot read Companion config %s: %w", path, err)
	}
	// Parser diagnostics can contain source lines, including credentials.
	md, err := toml.Decode(string(data), &s)
	if err != nil {
		var parse toml.ParseError
		if errors.As(err, &parse) {
			return s, fmt.Errorf("invalid TOML in %s at line %d", path, parse.Position.Line)
		}
		return s, fmt.Errorf("invalid settings in %s (dashboard.auto_listen must be a boolean, other settings must be strings)", path)
	}
	if len(md.Undecoded()) > 0 {
		return s, fmt.Errorf("unknown setting in %s (use dashboard.auto_listen, board.url, board.token, board.token_file, model.url, model.api, model.name, model.key or model.key_file)", path)
	}
	return s, nil
}

// SaveModel replaces the shared model for hints and daily play without copying environment
// overrides or carrying a credential over to a different provider.
func SaveModel(endpoint, api, name, key string) (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	s, err := readSettings(path)
	if err != nil {
		return "", err
	}
	s.Model.URL, s.Model.API, s.Model.Name = endpoint, api, name
	s.Model.Key, s.Model.KeyFile = key, ""
	data, err := toml.Marshal(s)
	if err != nil {
		return "", errors.New("cannot encode model settings")
	}
	return path, writePrivate(path, string(data), true)
}

// Pasted keys use the same private TOML format as config init. Give each
// profile its own file so pairing never rewrites a user's shared settings.
func PlayerKeyPath(name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		return "", errors.New("invalid profile name")
	}
	return userPath(filepath.Join("keys", name+".toml"))
}

func SavePlayerKey(name, endpoint, key string) (string, error) {
	path, err := PlayerKeyPath(name)
	if err != nil {
		return "", err
	}
	data, err := toml.Marshal(map[string]map[string]string{"board": {"url": endpoint, "token": key}})
	if err != nil {
		return "", errors.New("cannot encode player key")
	}
	if err := writePrivate(path, string(data), false); err != nil {
		return "", fmt.Errorf("could not save key at %s. Choose a new profile name or check file permissions: %w", path, err)
	}
	return path, nil
}

func PlayerKey(name, endpoint string) (string, error) {
	path, err := PlayerKeyPath(name)
	if err != nil {
		return "", err
	}
	s, err := readSettings(path)
	if err != nil {
		return "", err
	}
	if s.Board.URL != endpoint || s.Board.Token == "" || strings.ContainsAny(s.Board.Token, "\r\n") {
		return "", fmt.Errorf("check board.url and board.token in %s", path)
	}
	return s.Board.Token, nil
}
