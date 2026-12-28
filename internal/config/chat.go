package config

import (
	"errors"
	"net"
	"net/url"

	"github.com/ratibordas/go-mcp-codeweft/internal/chat"
)

// ChatProfile reads only the explicitly selected compatible provider. An
// embedding token must never be used as the default credential for another host.
func ChatProfile(lookup func(string) (string, bool)) (chat.OpenAI, error) {
	provider, _ := lookup("CODEWEFT_CHAT_PROVIDER")
	if provider != "openai" {
		return chat.OpenAI{}, errors.New("set CODEWEFT_CHAT_PROVIDER=openai for compatible chat")
	}
	endpoint, _ := lookup("CODEWEFT_CHAT_BASE_URL")
	trusted, _ := lookup("CODEWEFT_CHAT_TRUSTED")
	if err := validateEndpoint(endpoint, trusted == "true"); err != nil {
		return chat.OpenAI{}, err
	}
	model, _ := lookup("CODEWEFT_CHAT_MODEL")
	if model == "" {
		model = "qwen4-35b-a3b"
	}
	key, _ := lookup("CODEWEFT_CHAT_API_KEY")
	effort, _ := lookup("CODEWEFT_CHAT_REASONING")
	if effort != "" && effort != "low" {
		return chat.OpenAI{}, errors.New("CODEWEFT_CHAT_REASONING must be low or unset")
	}
	return chat.OpenAI{BaseURL: endpoint, APIKey: key, Model: model, LowReasoning: effort == "low"}, nil
}

func validateEndpoint(raw string, trusted bool) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("expected an HTTP(S) model base URL without credentials, query or fragment")
	}
	if !trusted && u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() {
		return errors.New("non-loopback model endpoint requires explicit trust")
	}
	return nil
}

func (cfg *Config) configureRanking(lookup func(string) (string, bool)) error {
	provider, _ := lookup("CODEWEFT_CHAT_PROVIDER")
	embeddings, _ := lookup("CODEWEFT_EMBEDDINGS")
	if embeddings != "" && embeddings != "ollama" {
		return errors.New("CODEWEFT_EMBEDDINGS must be ollama or unset")
	}
	cfg.DocumentEmbeddings = embeddings == "ollama"
	if provider != "ollama" && provider != "" {
		profile, err := ChatProfile(lookup)
		if err != nil {
			return err
		}
		cfg.CompatibleChat = &profile
	} else if effort, _ := lookup("CODEWEFT_CHAT_REASONING"); effort != "" {
		return errors.New("CODEWEFT_CHAT_REASONING requires CODEWEFT_CHAT_PROVIDER=openai")
	}
	if cfg.CompatibleChat == nil || cfg.DocumentEmbeddings {
		trusted, _ := lookup("CODEWEFT_OLLAMA_TRUSTED")
		return validateEndpoint(cfg.Ollama.BaseURL, trusted == "true")
	}
	return nil
}
