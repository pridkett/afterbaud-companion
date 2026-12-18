package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"afterbaud-companion/internal/config"
	"afterbaud-companion/internal/model"
	"afterbaud-companion/internal/profile"
)

func (ui setupUI) setupModel(ctx context.Context, player profile.Profile) error {
	ui.heading("4 / 4   LLM for game hints")
	if os.Getenv("COMPANION_MODELS") != "" {
		ui.line("", "Using the model profiles in COMPANION_MODELS. Unset it to configure a single model here.", 2, false)
		ui.line("", companionCommand()+" model show", 2, true)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ui.line("", "All player profiles share this model. Setup sends no requests to it.", 2, false)
	for _, env := range []string{"COMPANION_MODEL_URL", "COMPANION_MODEL"} {
		if os.Getenv(env) != "" {
			ui.line("", env+" overrides the saved setting until you unset it.", 2, false)
		}
	}
	if os.Getenv("COMPANION_MODEL_KEY") != "" {
		ui.line("", "COMPANION_MODEL_KEY will be used for the selected provider. Unset it to enter a different key.", 2, false)
	}
	endpoint, name, err := ui.chooseModel(cfg)
	if err != nil || endpoint == "" {
		return err
	}
	key, err := ui.modelKey(ctx, player, endpoint)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := config.SaveModel(endpoint, name, key)
	if err != nil {
		return err
	}
	fmt.Fprintln(ui, ui.paint("1;32", "Saved hints model"), name, "in", path)
	ui.line("", "Test with one fictional question (may incur a charge)", 2, false)
	ui.line("", companionCommand()+" model check", 2, true)
	return nil
}

func (ui setupUI) chooseModel(cfg config.Defaults) (string, string, error) {
	providers := []struct{ label, endpoint, hint string }{
		{"Ollama on this computer", "http://localhost:11434/v1/chat/completions", "Run ollama list and copy a name, for example llama3.2:3b."},
		{"LM Studio on this computer", "http://localhost:1234/v1/chat/completions", "Copy the model ID from LM Studio's local server."},
		{"OpenAI", "https://api.openai.com/v1/chat/completions", "Enter a chat model ID, for example gpt-4o-mini."},
		{"Other OpenAI-compatible server", "", "Use the model ID your server lists, for example local-model."},
	}
	for i, provider := range providers {
		ui.line(strconv.Itoa(i+1)+".", provider.label, 7, false)
	}
	action := "Skip for now"
	if cfg.ModelURL != "" || cfg.ModelName != "" || cfg.ModelKey.Ref() == config.ModelRef {
		action = "Keep current settings"
		if cfg.ModelName != "" {
			action += " (" + safeText(cfg.ModelName) + ")"
		}
		ui.line("", "Choosing a provider replaces the saved model and its key.", 2, false)
	}
	ui.line("Enter", action, 10, false)
	var endpoint, hint string
	var err error
	for {
		value, err := ui.ask("Provider:", false)
		if err != nil {
			return "", "", err
		}
		if value == "" {
			return "", "", nil
		}
		n, err := strconv.Atoi(value)
		if err == nil && n >= 1 && n <= len(providers) {
			endpoint, hint = providers[n-1].endpoint, providers[n-1].hint
			break
		}
		ui.line("", "Choose 1 through 4 or press Enter.", 2, false)
	}

	if endpoint == "" {
		ui.line("", "Enter the full chat URL, for example https://example.org/v1/chat/completions", 2, false)
		for {
			endpoint, err = ui.ask("Chat URL:", false)
			if err != nil {
				return "", "", err
			}
			if err := profile.ValidateEndpoint(endpoint); err != nil {
				fmt.Fprintln(ui, ui.paint("33", err.Error()))
				continue
			}
			break
		}
	} else {
		ui.line("", endpoint, 2, false)
	}
	ui.line("", hint, 2, false)
	for {
		name, err := ui.ask("Model ID:", false)
		if err != nil {
			return "", "", err
		}
		if model.ValidID(name) {
			return endpoint, name, nil
		}
		ui.line("", "Enter a model ID without spaces.", 2, false)
	}
}

func (ui setupUI) modelKey(ctx context.Context, player profile.Profile, endpoint string) (string, error) {
	if os.Getenv("COMPANION_MODEL_KEY") != "" {
		return "", nil
	}
	needsKey := (model.Profile{Endpoint: endpoint, API: "chat"}).ValidateProvider() != nil
	if needsKey {
		ui.line("", "Paste your provider's API key. It will be saved in a private plaintext file.", 2, false)
	} else {
		ui.line("", "Press Enter for a keyless server or paste a model API key to save it in private plaintext.", 2, false)
	}
	for {
		key, err := ui.ask("Model API key (hidden):", true)
		if err != nil {
			return "", err
		}
		if key == "" && needsKey {
			ui.line("", "This provider needs an API key. Paste it below.", 2, false)
			continue
		}
		if key != "" {
			boardKey, _ := profile.EndpointSecret(ctx, player.KeyRef, player.Endpoint)
			if key == boardKey || key == os.Getenv("AFTERBAUD_MCP_TOKEN") || strings.ContainsAny(key, "\r\n") {
				ui.line("", "Use a separate model API key, never your player key.", 2, false)
				continue
			}
		}
		return key, nil
	}
}
