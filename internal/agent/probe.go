package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/ratibordas/go-mcp-codeweft/internal/chat"
	"github.com/ratibordas/go-mcp-codeweft/internal/core"
)

type ChatCapabilities struct {
	LowReasoning bool        `json:"low_reasoning"`
	Tool         core.Timing `json:"tool"`
	Schema       core.Timing `json:"schema"`
}

// ProbeChat never receives a project, question or credentials from an MCP host.
// Only these synthetic requests may retry an explicitly rejected option.
func ProbeChat(ctx context.Context, profile chat.OpenAI) (ChatCapabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	profile.LowReasoning = true
	var result ChatCapabilities
	prompt := `Put L2 before L1. Submit exactly {"refs":["L2","L1"]}.`
	items := []core.Candidate{{Ref: "L1", Path: "a.go"}, {Ref: "L2", Path: "b.go"}}
	ranked, timing, err := NewRefiner(profile).Refine(ctx, prompt, items)
	if errors.Is(err, chat.ErrReasoning) {
		profile.LowReasoning = false
		ranked, timing, err = NewRefiner(profile).Refine(ctx, prompt, items)
	}
	if err != nil {
		return result, err
	}
	if ranked[0].Ref != "L2" {
		return result, errors.New("provider failed synthetic tool ranking")
	}
	result.Tool = timing
	start := time.Now()
	req := chat.Request{Messages: []chat.Message{{Role: "user", Content: prompt}}, MaxOutputTokens: 1024, Format: json.RawMessage(refsSchema)}
	reply, err := profile.Chat(ctx, req)
	if errors.Is(err, chat.ErrReasoning) {
		profile.LowReasoning = false
		reply, err = profile.Chat(ctx, req)
	}
	if err != nil {
		return result, err
	}
	var selection struct {
		Refs []string `json:"refs"`
	}
	if reply.FinishReason != "stop" || decodeStrict(json.RawMessage(reply.Message.Content), &selection) != nil || !slices.Equal(selection.Refs, []string{"L2", "L1"}) {
		return result, errors.New("provider failed synthetic structured response")
	}
	result.LowReasoning = profile.LowReasoning
	result.Schema = core.Timing{Generation: time.Since(start), ModelTurns: 1, PromptTokens: reply.PromptTokens, OutputTokens: reply.OutputTokens}
	return result, nil
}
