// Package chat describes one model turn independently of the embedding provider.
package chat

import (
	"context"
	"encoding/json"
)

type Client interface {
	Chat(context.Context, Request) (Response, error)
}

type Message struct {
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolName   string     `json:"tool_name,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Index     int             `json:"index,omitempty"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type Tool struct {
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

type Function struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type Request struct {
	MaxOutputTokens int
	Messages        []Message
	Tools           []Tool
	Format          json.RawMessage
}

type Response struct {
	Message                    Message
	FinishReason               string
	PromptTokens, OutputTokens int
}

func (c ToolCall) Result(content string) Message {
	return Message{Role: "tool", ToolName: c.Function.Name, ToolCallID: c.ID, Content: content}
}
