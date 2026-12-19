package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"COMPANION_CONFIG", "XDG_CONFIG_HOME", "AFTERBAUD_MCP_URL", "AFTERBAUD_MCP_TOKEN", "COMPANION_MODEL_URL", "COMPANION_MODEL_API", "COMPANION_MODEL", "COMPANION_MODEL_KEY"} {
		t.Setenv(name, "")
	}
	return home
}

func TestPathAndInit(t *testing.T) {
	home := isolate(t)
	check := func(want string) {
		t.Helper()
		if got, err := Path(); err != nil || got != want {
			t.Fatalf("path %q, %v, want %q", got, err, want)
		}
	}
	check(filepath.Join(home, ".config/afterbaud-companion/config.toml"))
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", home)
	check(filepath.Join(home, "afterbaud-companion/config.toml"))
	t.Setenv("COMPANION_CONFIG", "~/private/settings.toml")
	path := filepath.Join(home, "private/settings.toml")
	check(path)
	if _, err := Load(); err == nil {
		t.Fatal("missing explicit file silently ignored")
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "sensitive")
	if err := Init(path, false); err != nil {
		t.Fatal(err)
	}
	for p, mode := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != mode {
			t.Errorf("expected %o for %s", mode, p)
		}
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "sensitive") {
		t.Fatal("template included environment credential")
	}
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if Init(path, false) == nil {
		t.Fatal("replaced existing config")
	}
	if got, _ := os.ReadFile(path); string(got) != "keep" {
		t.Fatal("modified existing config")
	}
	if err := Init(path, true); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialFilesAndOverrides(t *testing.T) {
	home := isolate(t)
	t.Setenv("COMPANION_CONFIG", "~/settings.toml")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("settings.toml", `[board]
url = "https://board.example/mcp"
token_file = "board.token"
[model]
url = "https://model.example/chat"
name = "small"
key_file = "~/provider.key"`)
	write("board.token", "one\n")
	t.Setenv("COMPANION_MODEL", "large")
	cfg, err := Load()
	if err != nil || cfg.ModelName != "large" {
		t.Fatal("model name override", err)
	}
	if key, err := cfg.BoardKey.Resolve(cfg.BoardURL); err != nil || key != "one" {
		t.Fatal("relative token file", err)
	}
	if _, err := cfg.ModelKey.Resolve(cfg.ModelURL); err == nil {
		t.Fatal("missing key file")
	}
	write("provider.key", "two\r\n")
	if key, err := cfg.ModelKey.Resolve(cfg.ModelURL); err != nil || key != "two" {
		t.Fatal("home key file", err)
	}
	if err := os.Chmod(filepath.Join(home, "provider.key"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ModelKey.Resolve(cfg.ModelURL); err == nil {
		t.Fatal("public key file")
	}
	t.Setenv("AFTERBAUD_MCP_URL", "https://other.example/mcp")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.BoardKey.Resolve(cfg.BoardURL); err == nil {
		t.Fatal("sent saved token to another board")
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "replacement")
	if key, err := cfg.BoardKey.Resolve(cfg.BoardURL); err != nil || key != "replacement" {
		t.Fatal("token override", err)
	}
}

func TestRejectUnsafeSettings(t *testing.T) {
	home := isolate(t)
	path := filepath.Join(home, "settings.toml")
	t.Setenv("COMPANION_CONFIG", path)
	for _, input := range []string{`board.token = "sensitive`, `model.sensitive = "secret"`, `board.token = ["sensitive"]`} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("invalid TOML accepted or exposed")
		}
	}
	if err := os.WriteFile(path, []byte(`board.token = "sensitive"`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANION_CONFIG", path+".link")
	if _, err := Load(); err == nil {
		t.Fatal("followed symlink")
	}
	t.Setenv("COMPANION_CONFIG", path)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("accepted public settings")
	}
}

func TestRotatedKeysStayAtTheirConfiguredURLs(t *testing.T) {
	home := isolate(t)
	path := filepath.Join(home, "config.toml")
	t.Setenv("COMPANION_CONFIG", path)
	const original = "https://first.example/api"
	const other = "https://second.example/api"
	if err := os.WriteFile(path, []byte("[board]\nurl = \""+original+"\"\n[model]\nurl = \""+original+"\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANION_MODEL_KEY", "rotated-model")
	t.Setenv("AFTERBAUD_MCP_TOKEN", "rotated-board")
	for _, pair := range [][2]string{{original, other}, {other, original}} {
		if pair[0] == other {
			t.Setenv("COMPANION_MODEL_URL", other)
			t.Setenv("AFTERBAUD_MCP_URL", other)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		for c, want := range map[Credential]string{cfg.BoardKey: "rotated-board", cfg.ModelKey: "rotated-model"} {
			if got, err := c.Resolve(pair[0]); err != nil || got != want {
				t.Fatal("refused matching override", err)
			}
			if got, err := c.Resolve(pair[1]); err == nil || got != "" {
				t.Fatal("credential escaped its configured destination")
			}
		}
	}
}

func TestAutoListen(t *testing.T) {
	isolate(t)
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || !cfg.AutoListen {
		t.Fatal("missing settings should enable listening", err)
	}
	if err := Init(path, false); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || !cfg.AutoListen {
		t.Fatal("template should enable listening", err)
	}
	if err := os.WriteFile(path, []byte("[dashboard]\nauto_listen = \"false\""), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("accepted a string for auto_listen")
	}
}

func TestSaveModel(t *testing.T) {
	home := isolate(t)
	path := filepath.Join(home, "private.toml")
	t.Setenv("COMPANION_CONFIG", path)
	if err := os.WriteFile(path, []byte(`[board]
url = "https://board.example/mcp"
token_file = "board.key"
[dashboard]
auto_listen = false
[model]
key_file = "old.key"`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AFTERBAUD_MCP_TOKEN", "temporary")
	t.Setenv("COMPANION_MODEL_KEY", "temporary")
	if saved, err := SaveModel("https://model.example/chat", "chat", "small", "new-key"); err != nil || saved != path {
		t.Fatal("save model", err)
	}
	s, err := readSettings(path)
	if err != nil || s.Board.URL != "https://board.example/mcp" || s.Board.TokenFile != "board.key" || s.Board.Token != "" || s.Model.Key != "new-key" || s.Model.KeyFile != "" {
		t.Fatal("lost board settings, copied environment overrides or retained old model key")
	}
	if cfg, err := Load(); err != nil || cfg.AutoListen {
		t.Fatal("saving a model should preserve manual listening", err)
	}
}

func TestModelEndpoints(t *testing.T) {
	for _, tc := range []struct{ url, api, want, format string }{
		{"https://proxy.example", "", "https://proxy.example/v1/chat/completions", "chat"},
		{"https://proxy.example/", "responses", "https://proxy.example/v1/responses", "responses"},
		{"https://proxy.example/v1/", "messages", "https://proxy.example/v1/messages", "messages"},
		{"https://proxy.example/gateway/v1", "chat", "https://proxy.example/gateway/v1/chat/completions", "chat"},
		{"https://proxy.example/v1/messages", "", "https://proxy.example/v1/messages", "messages"},
		{"https://proxy.example/v1/responses", "", "https://proxy.example/v1/responses", "responses"},
		{"https://proxy.example/v1/chat/completions", "", "https://proxy.example/v1/chat/completions", "chat"},
		{"https://proxy.example/custom", "messages", "https://proxy.example/custom", "messages"},
		{"https://api.anthropic.com", "", "https://api.anthropic.com/v1/messages", "messages"},
	} {
		if endpoint, api := ModelEndpoint(tc.url, tc.api); endpoint != tc.want || api != tc.format {
			t.Errorf("%s with %q gave %q, %q", tc.url, tc.api, endpoint, api)
		}
	}
}

func TestModelBaseCredential(t *testing.T) {
	isolate(t)
	if _, err := SaveModel("https://proxy.example", "responses", "test", "secret"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil || cfg.ModelURL != "https://proxy.example/v1/responses" || cfg.ModelAPI != "responses" {
		t.Fatal("wrong TOML route", err)
	}
	if key, err := cfg.ModelKey.Resolve(cfg.ModelURL); err != nil || key != "secret" {
		t.Fatal("base credential unavailable")
	}
	t.Setenv("COMPANION_MODEL_URL", "https://other.example")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.ModelKey.Resolve(cfg.ModelURL); err == nil {
		t.Fatal("credential followed a different server")
	}
}
