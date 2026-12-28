package provider

import (
	"context"
	"time"
)

// Optional capabilities. A front end or the engine type-asserts a Provider
// to one of these; providers that lack one keep working through Ask.
// WrAPI implements all of them by running its CLI (wrapi chain/agent/prompt).

// Event is one step of a running chain or agent, as it happens.
type Event struct {
	Time time.Time `json:"time"`
	// Type is step | result | skip | wait | note | session | round | action |
	// handover | done | error (the union of WrAPI chain and agent events).
	Type    string `json:"type"`
	Run     string `json:"run,omitempty"`   // run id
	Chain   string `json:"chain,omitempty"` // chain events
	Step    string `json:"step,omitempty"`  // chain step name or agent step number
	Round   int    `json:"round,omitempty"`
	Tool    string `json:"tool,omitempty"` // agent action tool (read, edit, run, …)
	Arg     string `json:"arg,omitempty"`  // agent action argument
	OK      bool   `json:"ok"`
	Text    string `json:"text,omitempty"`
	Session string `json:"session,omitempty"`
}

// Steering selects WrAPI prompts. Each field takes prompt names (a,b) or
// literal text; empty means the WrAPI default.
type Steering struct {
	System  string `json:"system,omitempty"`
	Role    string `json:"role,omitempty"`
	Context string `json:"context,omitempty"`
}

// ChainSpec is one chain run.
type ChainSpec struct {
	Name   string            `json:"name"`             // NAME or NAME+NAME (a pipe)
	Input  string            `json:"input,omitempty"`  // the main input, sent on stdin
	Inputs map[string]string `json:"inputs,omitempty"` // named inputs (-i name=value)
	Dir    string            `json:"dir,omitempty"`    // directory the chain may see
	Write  bool              `json:"write,omitempty"`  // may change files in Dir
	Driver string            `json:"driver,omitempty"`
	Asks   int               `json:"asks,omitempty"`   // message limit (0: none)
	Rounds int               `json:"rounds,omitempty"` // round limit (0: none)
	Steering
}

// Unlimited lifts a limit of an AgentSpec whose zero value means "the
// backend's default": Steps: Unlimited, Timeout: Unlimited.
const Unlimited = -1

// AgentSpec is one agent run on a directory.
type AgentSpec struct {
	Task     string        `json:"task"`
	Dir      string        `json:"dir"`
	Driver   string        `json:"driver,omitempty"`
	ReadOnly bool          `json:"read_only,omitempty"` // change nothing
	NoRun    bool          `json:"no_run,omitempty"`    // run no commands
	Net      bool          `json:"net,omitempty"`       // commands may use the network
	Steps    int           `json:"steps,omitempty"`     // reply limit (0: WrAPI default, Unlimited: none)
	Timeout  time.Duration `json:"timeout,omitempty"`   // 0: WrAPI default, Unlimited: none
	Fn       []string      `json:"fn,omitempty"`        // @fn functions to offer
	Steering
}

// ChainInfo describes an installed chain.
type ChainInfo struct {
	Name   string       `json:"name"`
	About  string       `json:"about,omitempty"`
	Inputs []ChainInput `json:"inputs,omitempty"`
	Source string       `json:"source,omitempty"`
}

// ChainInput is one declared chain input.
type ChainInput struct {
	Name     string `json:"name"`
	Required bool   `json:"required,omitempty"`
	Default  string `json:"default,omitempty"`
}

// PromptInfo describes a WrAPI prompt (system/role/context/task/driver).
type PromptInfo struct {
	Name   string `json:"name"`
	About  string `json:"about,omitempty"`
	Source string `json:"source,omitempty"`
}

// OnEvent receives events while a run goes on; it may be nil.
type OnEvent func(Event)

// Chainer runs operation chains.
type Chainer interface {
	Chains(ctx context.Context) ([]ChainInfo, error)
	ShowChain(ctx context.Context, name string) (string, error)
	RunChain(ctx context.Context, s ChainSpec, on OnEvent) (Answer, error)
}

// Agenter lets an agent work on a directory until the task is done.
type Agenter interface {
	RunAgent(ctx context.Context, s AgentSpec, on OnEvent) (Answer, error)
}

// Prompter lists and shows the backend's named prompts.
type Prompter interface {
	Prompts(ctx context.Context) ([]PromptInfo, error)
	ShowPrompt(ctx context.Context, name string) (string, error)
}
