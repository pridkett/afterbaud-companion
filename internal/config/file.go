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

[board]
# url = "http://127.0.0.1:8080/mcp"
# token = ""
# token_file = "board.token"

[model]
# url = "http://127.0.0.1:8081/v1/chat/completions"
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
	root := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if !filepath.IsAbs(root) {
		root = "~/.config"
	}
	return expandHome(filepath.Join(root, "afterbaud-companion", "config.toml"))
}

// Init publishes only a complete template. Never follow a destination
// symlink or truncate a file another process may have just created.
func Init(path string, force bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(template)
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
		return errors.New("configuration already exists. Edit it or use config init --force to replace it")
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
	Board struct {
		URL       string `toml:"url"`
		Token     string `toml:"token"`
		TokenFile string `toml:"token_file"`
	} `toml:"board"`
	Model struct {
		URL     string `toml:"url"`
		Name    string `toml:"name"`
		Key     string `toml:"key"`
		KeyFile string `toml:"key_file"`
	} `toml:"model"`
}

func readSettings(path string) (settings, error) {
	var s settings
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
		return s, fmt.Errorf("invalid settings in %s (expected strings)", path)
	}
	if len(md.Undecoded()) > 0 {
		return s, fmt.Errorf("unknown setting in %s (use board.url, board.token, board.token_file, model.url, model.name, model.key or model.key_file)", path)
	}
	return s, nil
}
