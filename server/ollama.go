package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/config"
	"github.com/rayllanls/echis/db"
)

// storedKey returns the stored key of a profile for a request to baseURL. A key saved for another
// endpoint is not sent to a local one, which works without it.
func storedKey(p *db.LLMProfile, baseURL string) string {
	trim := func(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }
	if config.KeyOptional(baseURL) && trim(p.BaseURL) != trim(baseURL) {
		return ""
	}
	return p.APIKey
}

type ollamaInfo struct {
	Tools   bool // the model supports tool calls
	Context int  // context the model was loaded with, in tokens; 0 = unknown
}

// ollamaModel asks an Ollama server about the model that has just answered. Ollama cuts whatever does
// not fit in the context it was started with and says nothing, so the size has to be shown to the user.
// ok=false when the endpoint is not a local Ollama.
func ollamaModel(ctx context.Context, cfg agent.Config) (info ollamaInfo, ok bool) {
	if !cfg.KeyOptional() || cfg.Proxy != "" {
		return info, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	root := strings.TrimSuffix(strings.TrimRight(cfg.BaseURL, "/"), "/v1")
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	call := func(method, path string, body []byte, out any) bool {
		req, err := http.NewRequestWithContext(ctx, method, root+path, bytes.NewReader(body))
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out) == nil
	}
	var show struct {
		Capabilities []string `json:"capabilities"`
	}
	body, _ := json.Marshal(map[string]string{"model": cfg.Model})
	if !call(http.MethodPost, "/api/show", body, &show) || len(show.Capabilities) == 0 {
		return info, false
	}
	info.Tools = slices.Contains(show.Capabilities, "tools")
	var loaded struct {
		Models []struct {
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
		} `json:"models"`
	}
	if call(http.MethodGet, "/api/ps", nil, &loaded) {
		for _, m := range loaded.Models {
			if m.Name == cfg.Model || m.Name == cfg.Model+":latest" {
				info.Context = m.ContextLength
			}
		}
	}
	return info, true
}
