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
	ui.heading("4 / 4   LLM for game hints and daily play")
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
	ui.line("", "Daily play sends the character story and selected game stats to this model by default. Calls may cost money. Use --deterministic for local play.", 2, false)
	for _, env := range []string{"COMPANION_MODEL_URL", "COMPANION_MODEL_API", "COMPANION_MODEL"} {
		if os.Getenv(env) != "" {
			ui.line("", env+" overrides the saved setting until you unset it.", 2, false)
		}
	}
	if os.Getenv("COMPANION_MODEL_KEY") != "" {
		ui.line("", "COMPANION_MODEL_KEY will be used for the selected provider. Unset it to enter a different key.", 2, false)
	}
	choice, err := ui.chooseModel(cfg)
	if err != nil || choice.Endpoint == "" {
		return err
	}
	key, err := ui.modelKey(ctx, player, choice)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := config.SaveModel(choice.Endpoint, choice.API, choice.Model, key)
	if err != nil {
		return err
	}
	fmt.Fprintln(ui, ui.paint("1;32", "Saved model for hints and daily play"), choice.Model, "in", path)
	ui.line("", "Test with one fictional question (may incur a charge)", 2, false)
	ui.line("", companionCommand()+" model check", 2, true)
	return nil
}

func (ui setupUI) chooseModel(cfg config.Defaults) (model.Profile, error) {
	providers := []struct{ label, base, api, hint string }{
		{"Ollama on this computer", "http://localhost:11434", "chat", "Run ollama list and copy a name, for example llama3.2:3b."},
		{"LM Studio on this computer", "http://localhost:1234", "chat", "Copy the model ID from LM Studio's local server."},
		{"OpenAI Responses", "https://api.openai.com", "responses", "Enter a model ID available to your OpenAI account."},
		{"Proxy or custom server", "", "", "Enter the model ID your server lists, for example local-model."},
		{"Anthropic Messages", "https://api.anthropic.com", "messages", "Enter a Claude model ID available to your Anthropic account."},
		{"OpenAI Chat Completions", "https://api.openai.com", "chat", "Enter a chat model ID, for example gpt-4o-mini."},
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
	var choice model.Profile
	var hint string
	for {
		value, err := ui.ask("Provider:", false)
		if err != nil {
			return choice, err
		}
		if value == "" {
			return choice, nil
		}
		n, err := strconv.Atoi(value)
		if err == nil && n >= 1 && n <= len(providers) {
			p := providers[n-1]
			choice.Endpoint, choice.API, hint = p.base, p.api, p.hint
			break
		}
		ui.line("", "Choose 1 through 6 or press Enter.", 2, false)
	}

	if choice.Endpoint == "" {
		var err error
		choice.Endpoint, choice.API, err = ui.customServer()
		if err != nil {
			return choice, err
		}
	}
	target, _ := config.ModelEndpoint(choice.Endpoint, choice.API)
	ui.line("", "POST "+target, 2, false)
	ui.line("", hint, 2, false)
	for {
		name, err := ui.ask("Model ID:", false)
		if err != nil {
			return choice, err
		}
		if model.ValidID(name) {
			choice.Model = name
			return choice, nil
		}
		ui.line("", "Enter a model ID without spaces.", 2, false)
	}
}

func (ui setupUI) customServer() (string, string, error) {
	ui.line("", "Enter just the server address, for example https://proxy.example.org. Full endpoints also work.", 2, false)
	for {
		base, err := ui.ask("Server URL:", false)
		if err != nil {
			return "", "", err
		}
		if err := profile.ValidateEndpoint(base); err != nil {
			fmt.Fprintln(ui, ui.paint("33", err.Error()))
			continue
		}
		if api := config.EndpointAPI(base); api != "" {
			return base, api, nil
		}
		ui.line("1.", "OpenAI Chat Completions", 7, false)
		ui.line("2.", "OpenAI Responses", 7, false)
		ui.line("3.", "Anthropic Messages", 7, false)
		for {
			answer, err := ui.ask("API [1]:", false)
			if err != nil {
				return "", "", err
			}
			switch answer {
			case "", "1", "chat":
				return base, "chat", nil
			case "2", "responses":
				return base, "responses", nil
			case "3", "messages":
				return base, "messages", nil
			}
			ui.line("", "Choose 1, 2 or 3.", 2, false)
		}
	}
}

func (ui setupUI) modelKey(ctx context.Context, player profile.Profile, choice model.Profile) (string, error) {
	if os.Getenv("COMPANION_MODEL_KEY") != "" {
		return "", nil
	}
	needsKey := choice.ValidateProvider() != nil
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
