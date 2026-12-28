package config_test

import (
	"testing"

	"github.com/ratibordas/go-mcp-codeweft/internal/config"
)

func TestChatTrustIsOptInAndIndependentOfOllama(t *testing.T) {
	env := map[string]string{"CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": "https://chat.example.invalid/v1", "CODEWEFT_CHAT_API_KEY": "chat", "CODEWEFT_OLLAMA_TOKEN": "embed"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	if _, err := config.ChatProfile(lookup); err == nil {
		t.Fatal("non-loopback without trust")
	}
	env["CODEWEFT_CHAT_TRUSTED"] = "true"
	cfg, err := config.ChatProfile(lookup)
	if err != nil || cfg.APIKey != "chat" || cfg.Model != "qwen4-35b-a3b" || cfg.LowReasoning {
		t.Fatal("wrong chat defaults")
	}
	env["CODEWEFT_CHAT_REASONING"] = "high"
	if _, err := config.ChatProfile(lookup); err == nil {
		t.Fatal("unsupported effort")
	}
	env["CODEWEFT_CHAT_REASONING"] = "low"
	for _, endpoint := range []string{"", "file:///tmp", "https://user@chat.example.invalid", "https://host?secret=yes", "https://host#secret"} {
		env["CODEWEFT_CHAT_BASE_URL"] = endpoint
		if _, err := config.ChatProfile(lookup); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
}

func TestRerankModeChecksEachProviderSeparately(t *testing.T) {
	root := t.TempDir()
	env := map[string]string{"CODEWEFT_MODE": "rerank", "CODEWEFT_CHAT_PROVIDER": "openai", "CODEWEFT_CHAT_BASE_URL": "http://localhost/v1", "CODEWEFT_OLLAMA_URL": "https://ollama.example.invalid"}
	load := func() error {
		_, err := config.Load([]string{"--project", root}, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		return err
	}
	if err := load(); err != nil {
		t.Fatal(err)
	}
	env["CODEWEFT_EMBEDDINGS"] = "ollama"
	if load() == nil {
		t.Fatal("implicit trust for embeddings")
	}
	env["CODEWEFT_OLLAMA_TRUSTED"] = "true"
	if err := load(); err != nil {
		t.Fatal(err)
	}
	env["CODEWEFT_CHAT_PROVIDER"] = "invalid"
	if load() == nil {
		t.Fatal("unexpected fallback to Ollama")
	}
	env["CODEWEFT_MODE"] = "direct"
	if err := load(); err != nil {
		t.Fatal("direct mode depends on chat", err)
	}
}
