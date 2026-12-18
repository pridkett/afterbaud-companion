package config

import (
	"net/url"
	"strings"
)

var modelPaths = map[string]string{
	"chat":      "/chat/completions",
	"responses": "/responses",
	"messages":  "/messages",
}

// EndpointAPI recognizes explicit operation paths so old full URLs still work.
func EndpointAPI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	for api, path := range modelPaths {
		if strings.HasSuffix(strings.TrimRight(u.EscapedPath(), "/"), path) {
			return api
		}
	}
	return ""
}

// ModelEndpoint expands a server root or versioned base. Preserve arbitrary
// custom paths, including proxies with a nonstandard operation URL.
func ModelEndpoint(raw, api string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return raw, api
	}
	if api == "" {
		api = EndpointAPI(raw)
		if api == "" {
			api = "chat"
			if strings.EqualFold(u.Hostname(), "api.anthropic.com") {
				api = "messages"
			}
		}
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if suffix, ok := modelPaths[api]; ok {
		switch {
		case path == "":
			return strings.TrimRight(raw, "/") + "/v1" + suffix, api
		case strings.HasSuffix(path, "/v1"):
			return strings.TrimRight(raw, "/") + suffix, api
		}
	}
	return raw, api
}
