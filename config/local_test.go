package config

import "testing"

func TestKeyOptional(t *testing.T) {
	for address, want := range map[string]bool{
		"http://127.0.0.1:11434/v1":                true,
		"http://localhost:11434/v1":                true,
		"http://LOCALHOST:11434":                   true,
		"http://[::1]:11434/v1":                    true,
		"http://192.168.0.20:1234/v1":              true,
		"http://100.100.1.2:11434/v1":              true,
		"http://ollama:11434/v1":                   true,
		"http://host.docker.internal:11434/v1":     true,
		"http://gpu.lan:8000/v1":                   true,
		"":                                         false,
		"localhost:11434":                          false,
		"https://api.openai.com/v1":                false,
		"https://ollama.com/v1":                    false,
		"http://8.8.8.8/v1":                        false,
		"http://169.254.169.254/v1":                false,
		"https://localhost.example.com/v1":         false,
		"https://api.openai.com@127.0.0.1.nip.io/": false,
	} {
		if got := KeyOptional(address); got != want {
			t.Errorf("KeyOptional(%q) = %v, want %v", address, got, want)
		}
	}
}
