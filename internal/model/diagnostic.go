package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"unicode"
)

// Only synthetic checks may show provider diagnostics. Live game requests
// can contain private player data that providers sometimes echo in errors.
func providerMessage(body []byte, key string) string {
	var value any
	if json.Unmarshal(body, &value) != nil {
		text := strings.TrimSpace(string(body))
		if strings.HasPrefix(text, "<") || strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
			return ""
		}
		return cleanMessage(text, key)
	}
	for {
		switch v := value.(type) {
		case string:
			return cleanMessage(v, key)
		case map[string]any:
			if v["error"] != nil {
				value = v["error"]
				continue
			}
			message, _ := v["message"].(string)
			if message == "" {
				message, _ = v["detail"].(string)
			}
			code, _ := v["code"].(string)
			if code == "" {
				code, _ = v["type"].(string)
			}
			if code != "" && code != "error" {
				message = strings.TrimSpace(message + " (" + code + ")")
			}
			return cleanMessage(message, key)
		default:
			return ""
		}
	}
}

func cleanMessage(text, key string) string {
	for _, secret := range []string{key, os.Getenv("AFTERBAUD_MCP_TOKEN"), os.Getenv("COMPANION_MODEL_KEY")} {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	text = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > 512 {
		return string(runes[:512]) + "..."
	}
	return string(runes)
}

func statusError(status int, detail string) error {
	message := fmt.Sprintf("HTTP %d %s", status, http.StatusText(status))
	if detail != "" {
		message += " — " + detail
	}
	if status == http.StatusTooManyRequests {
		return fmt.Errorf("%s (%w)", message, ErrRateLimit)
	}
	return errors.New(message)
}
