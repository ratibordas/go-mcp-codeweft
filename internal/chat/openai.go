package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

type OpenAI struct {
	BaseURL, APIKey, Model string
	LowReasoning           bool
}

var ErrReasoning = errors.New("provider rejected reasoning_effort")

// HTTPClient keeps model traffic on the explicitly configured endpoint.
func HTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

var client = HTTPClient(30 * time.Second)

func (c OpenAI) Chat(ctx context.Context, r Request) (Response, error) {
	// OpenAI encodes arguments as strings and links results by ID, not name.
	messages := slices.Clone(r.Messages)
	for i := range messages {
		m := &messages[i]
		m.ToolName = ""
		m.ToolCalls = slices.Clone(m.ToolCalls)
		for j := range m.ToolCalls {
			fn := &m.ToolCalls[j].Function
			fn.Arguments, _ = json.Marshal(string(fn.Arguments))
		}
	}
	body := map[string]any{"model": c.Model, "messages": messages, "temperature": 0, "stream": false, "max_tokens": r.MaxOutputTokens}
	if len(r.Tools) > 0 {
		body["tools"] = r.Tools
		body["tool_choice"] = "required"
	}
	if len(r.Format) > 0 {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "ranking", "strict": true, "schema": r.Format}}
	}
	if c.LowReasoning {
		body["reasoning_effort"] = "low"
	}
	data, err := json.Marshal(body)
	if err != nil {
		return Response{}, errors.New("invalid chat request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return Response{}, errors.New("invalid chat endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, errors.New("chat transport unavailable")
	}
	defer response.Body.Close()
	if c.LowReasoning && (response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnprocessableEntity) {
		b, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		if bytes.Contains(bytes.ToLower(b), []byte("reasoning_effort")) {
			return Response{}, ErrReasoning
		}
	}
	if response.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("chat status %d", response.StatusCode)
	}
	var envelope struct {
		Choices []struct {
			Message Message
			Reason  string `json:"finish_reason"`
		}
		Usage struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
		}
	}
	const maxBody = 1 << 20
	data, err = io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(data) > maxBody || json.Unmarshal(data, &envelope) != nil || len(envelope.Choices) != 1 {
		return Response{}, errors.New("invalid chat response")
	}
	choice := envelope.Choices[0]
	reply := Response{Message: choice.Message, FinishReason: choice.Reason, PromptTokens: envelope.Usage.Prompt, OutputTokens: envelope.Usage.Completion}
	for i := range reply.Message.ToolCalls {
		call := &reply.Message.ToolCalls[i]
		var args string
		if call.ID == "" || call.Type != "function" || json.Unmarshal(call.Function.Arguments, &args) != nil || !json.Valid([]byte(args)) {
			return reply, errors.New("invalid chat tool call")
		}
		call.Function.Arguments = json.RawMessage(args)
	}
	return reply, nil
}
