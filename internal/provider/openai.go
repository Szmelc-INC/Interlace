package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func init() {
	Register("openai", newOpenAI)
	// Aliases for local servers that speak the same protocol.
	Register("ollama", func(s Settings) (Provider, error) {
		if s.URL == "" {
			s.URL = "http://127.0.0.1:11434/v1"
		}
		return newOpenAI(s)
	})
}

// OpenAI talks to any OpenAI-compatible /chat/completions endpoint
// (OpenAI, OpenRouter, Ollama, llama.cpp, LM Studio, WrAPI's /v1, …).
// Settings.URL is the base that ends in /v1.
type OpenAI struct {
	s Settings
	c *http.Client
}

func newOpenAI(s Settings) (Provider, error) {
	if s.URL == "" {
		s.URL = DefaultWrAPIURL + "/v1"
	}
	return &OpenAI{s: s, c: &http.Client{Timeout: s.Timeout}}, nil
}

// Name implements Provider.
func (o *OpenAI) Name() string { return "openai" }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Ask implements Provider. Role and Context become one system message.
// Session is ignored: the protocol is stateless.
func (o *OpenAI) Ask(ctx context.Context, r Request) (Answer, error) {
	if err := validate(r); err != nil {
		return Answer{}, err
	}
	var sys []string
	if s := strings.TrimSpace(r.Role); s != "" {
		sys = append(sys, s)
	}
	if s := strings.TrimSpace(r.Context); s != "" {
		sys = append(sys, "## Context\n\n"+s)
	}
	msgs := []chatMessage{}
	if len(sys) > 0 {
		msgs = append(msgs, chatMessage{"system", strings.Join(sys, "\n\n")})
	}
	msgs = append(msgs, chatMessage{"user", r.Prompt})
	body := map[string]any{"messages": msgs}
	if m := first(r.Model, r.Driver, o.s.Model, o.s.Driver); m != "" {
		body["model"] = m
	}
	start := time.Now()
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message      chatMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := call(ctx, o.c, http.MethodPost, join(o.s.URL, "/chat/completions"), o.s.Token, body, &out); err != nil {
		return Answer{}, fmt.Errorf("openai-compatible %s: %w", o.s.URL, err)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return Answer{}, errors.New("openai-compatible: empty completion")
	}
	return Answer{
		Text:    out.Choices[0].Message.Content,
		Model:   out.Model,
		Partial: out.Choices[0].FinishReason == "length",
		Elapsed: time.Since(start),
	}, nil
}

// Drivers implements Provider with GET /models.
func (o *OpenAI) Drivers(ctx context.Context) ([]Driver, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := call(ctx, o.c, http.MethodGet, join(o.s.URL, "/models"), o.s.Token, nil, &out); err != nil {
		return nil, fmt.Errorf("openai-compatible %s: %w", o.s.URL, err)
	}
	ds := make([]Driver, 0, len(out.Data))
	for _, d := range out.Data {
		ds = append(ds, Driver{ID: d.ID})
	}
	return ds, nil
}
