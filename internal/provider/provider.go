// Package provider is the contract between Interlace and any AI backend.
//
// A Provider answers one Request. Transport settings (URL, token, timeout)
// belong to the constructor, never to the Request, so callers stay identical
// whichever backend is configured. New backends plug in with Register.
package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Request is one question with the context Interlace composed for it.
type Request struct {
	// Role is who the model should be (Interlace base prompt + mode).
	Role string
	// Context is what the model should know (target facts, skills, docs).
	Context string
	// Prompt is the task or question itself. Required.
	Prompt string
	// Driver selects a WrAPI site or pool ("" = provider default).
	Driver string
	// Model selects a model on OpenAI-compatible backends ("" = default).
	Model string
	// Session continues a conversation; "" means a one-shot ephemeral ask.
	Session string
}

// Source is a citation returned with an answer.
type Source struct {
	Title string `json:"title,omitempty"`
	URL   string `json:"url"`
}

// Answer is what a provider returns.
type Answer struct {
	Text    string   `json:"text"`
	Sources []Source `json:"sources,omitempty"`
	Driver  string   `json:"driver,omitempty"`
	Model   string   `json:"model,omitempty"`
	Session string   `json:"session,omitempty"`
	// Run is the id of a WrAPI chain or agent run (see wrapi chain/agent log).
	Run     string        `json:"run,omitempty"`
	Partial bool          `json:"partial,omitempty"`
	Elapsed time.Duration `json:"elapsed_ns,omitempty"`
}

// Driver is a selectable backend site or model.
type Driver struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// Provider answers requests.
type Provider interface {
	Name() string
	Ask(ctx context.Context, r Request) (Answer, error)
	Drivers(ctx context.Context) ([]Driver, error)
}

// Settings configure a provider at construction time.
type Settings struct {
	URL     string
	Token   string
	Driver  string
	Model   string
	Timeout time.Duration
	// Bin is the wrapi program for chains, agents and prompts ("" = wrapi).
	Bin string
}

// Factory builds a provider from settings.
type Factory func(Settings) (Provider, error)

var factories = map[string]Factory{}

// Register adds a provider factory under name. Later registrations win.
func Register(name string, f Factory) { factories[strings.ToLower(name)] = f }

// Names lists registered provider names, sorted.
func Names() []string {
	out := make([]string, 0, len(factories))
	for n := range factories {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// New builds the provider registered under name.
func New(name string, s Settings) (Provider, error) {
	f, ok := factories[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q (known: %s)", name, strings.Join(Names(), ", "))
	}
	if s.Timeout <= 0 {
		s.Timeout = 180 * time.Second
	}
	return f(s)
}

// ErrEmptyPrompt is returned when a request has no prompt.
var ErrEmptyPrompt = errors.New("prompt is required")

func validate(r Request) error {
	if strings.TrimSpace(r.Prompt) == "" {
		return ErrEmptyPrompt
	}
	return nil
}

// Limiter is implemented by providers that know how long one message may be
// for a driver. MaxPrompt returns 0 when the limit is unknown.
type Limiter interface {
	MaxPrompt(ctx context.Context, driver string) int
}

// TooLongError reports a request the backend rejected as too long. Have and
// Max are in characters; either is 0 when the backend did not say.
type TooLongError struct {
	Have, Max int
	Msg       string
}

func (e *TooLongError) Error() string { return e.Msg }
