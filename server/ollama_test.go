package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func llmCall(t *testing.T, handler http.HandlerFunc, body map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(raw))))
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return out
}

func ollamaServer(t *testing.T) *Server {
	t.Helper()
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	t.Cleanup(func() { m.Close() })
	td := t.TempDir()
	return New(context.Background(), m, td, td, td)
}

// A local endpoint works without a key, and never receives the key of another provider.
func TestLocalLLMWithoutKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-from-environment")
	tools := true
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Authorization"); strings.Contains(a, "sk-") {
			t.Errorf("%s received a key: %s", r.URL.Path, a)
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"small:1b"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
		case "/api/show":
			if tools {
				fmt.Fprint(w, `{"capabilities":["completion","tools"]}`)
			} else {
				fmt.Fprint(w, `{"capabilities":["completion"]}`)
			}
		case "/api/ps":
			fmt.Fprint(w, `{"models":[{"name":"small:1b","context_length":4096}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	base := fake.URL + "/v1"
	s := ollamaServer(t)
	s.cfgMu.Lock()
	s.llmCfg.APIKey = "sk-global"
	s.cfgMu.Unlock()

	hosted, err := s.m.pg.SaveProfile(&db.LLMProfile{Name: "t-hosted", Format: "openai", Model: "small:1b", BaseURL: "https://api.example.com/v1", APIKey: "sk-hosted"})
	if err != nil {
		t.Fatal(err)
	}
	local, err := s.m.pg.SaveProfile(&db.LLMProfile{Name: "t-local", Format: "openai", Model: "small:1b", BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	missing, err := s.m.pg.SaveProfile(&db.LLMProfile{Name: "t-missing", Format: "openai", Model: "small:1b", BaseURL: "https://api.example.com/v1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.m.pg.Exec(`DELETE FROM llm_profiles WHERE id IN ($1,$2,$3)`, hosted, local, missing)
	})

	for _, profile := range []any{nil, local, hosted} { // hosted: its address was changed in the form
		req := map[string]any{"provider": "openai", "model": "small:1b", "base_url": base, "streaming": false}
		if profile != nil {
			req["profile_id"] = profile
		}
		if out := llmCall(t, s.pgListModels, req); out["ok"] != true || fmt.Sprint(out["models"]) != "[small:1b]" {
			t.Fatalf("models: %v", out)
		}
		if out := llmCall(t, s.testLLM, req); out["ok"] != true || out["context_tokens"] != float64(4096) {
			t.Fatalf("test: %v", out)
		}
	}
	tools = false
	req := map[string]any{"provider": "openai", "model": "small:1b", "base_url": base, "streaming": false}
	if out := llmCall(t, s.testLLM, req); out["ok"] != false || !strings.Contains(fmt.Sprint(out["error"]), "tool calls") {
		t.Fatalf("model without tools accepted: %v", out)
	}
	out := llmCall(t, s.pgListModels, map[string]any{"provider": "openai", "base_url": "https://api.example.com/v1"})
	if out["ok"] != false {
		t.Fatalf("a hosted endpoint was accepted without a key: %v", out)
	}

	if _, _, ok := s.providerForProfile(local); !ok {
		t.Fatal("the local profile has no provider")
	}
	if _, _, ok := s.providerForProfile(missing); ok {
		t.Fatal("a hosted profile without a key got a provider")
	}
	for id, want := range map[int64]bool{local: true, missing: false} {
		p, err := s.m.pg.ProfileByID(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.resolutionFromProfile(p, "task"); got.Available != want {
			t.Fatalf("%s: %+v", p.Name, got)
		}
		if got := llmProfileDTO(p).KeyOptional; got != want {
			t.Fatalf("%s: key_optional = %v", p.Name, got)
		}
	}
}

// Real Ollama: ECHIS_TEST_OLLAMA=<model>, with the server at 127.0.0.1:11434.
func TestRealOllama(t *testing.T) {
	model := os.Getenv("ECHIS_TEST_OLLAMA")
	if model == "" {
		t.Skip("ECHIS_TEST_OLLAMA is not set")
	}
	s := ollamaServer(t)
	for _, streaming := range []bool{true, false} {
		req := map[string]any{"provider": "openai", "model": model, "base_url": "http://127.0.0.1:11434/v1", "streaming": streaming}
		out := llmCall(t, s.testLLM, req)
		t.Log(out)
		if out["ok"] != true || out["context_tokens"].(float64) < 1 {
			t.Fatalf("streaming %v: %v", streaming, out)
		}
	}
	out := llmCall(t, s.pgListModels, map[string]any{"provider": "openai", "base_url": "http://127.0.0.1:11434/v1"})
	if !strings.Contains(fmt.Sprint(out["models"]), model) {
		t.Fatal(out)
	}
}
