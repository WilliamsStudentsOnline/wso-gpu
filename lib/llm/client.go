// Package llm talks to the local Ollama server, one generation at a time
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	// JSON schema (or "json") constraining the reply
	Format  json.RawMessage `json:"format,omitempty"`
	Options map[string]any  `json:"options,omitempty"`
	Think   *bool           `json:"think,omitempty"`
}

type ChatResponse struct {
	Content  string
	Duration time.Duration
}

type Client struct {
	base string
	http *http.Client
	// Capacity 1: the 6GB GPU holds one model, so generations queue here
	slot chan struct{}
}

func New(baseURL string) *Client {
	return &Client{
		base: strings.TrimRight(baseURL, "/"),
		http: &http.Client{},
		slot: make(chan struct{}, 1),
	}
}

// Chat waits for the GPU, then runs one non-streaming chat completion
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return ChatResponse{}, ctx.Err()
	}
	defer func() { <-c.slot }()

	body, err := json.Marshal(struct {
		ChatRequest
		Stream bool `json:"stream"`
	}{req, false})
	if err != nil {
		return ChatResponse{}, err
	}
	var out struct {
		Message       Message `json:"message"`
		TotalDuration int64   `json:"total_duration"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/chat", body, &out); err != nil {
		return ChatResponse{}, err
	}
	return ChatResponse{Content: out.Message.Content, Duration: time.Duration(out.TotalDuration)}, nil
}

// Models lists locally pulled model names; doubles as a liveness check
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/tags", nil, &out); err != nil {
		return nil, err
	}
	names := make([]string, len(out.Models))
	for i, m := range out.Models {
		names[i] = m.Name
	}
	return names, nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("ollama %s: %s: %s", path, resp.Status, bytes.TrimSpace(msg))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
