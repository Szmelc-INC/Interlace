// Package recipe is the registry of things Interlace can do with a target:
// answer, explain, guide, write a README, a man page, a tldr page, a skill…
// A recipe is data (instructions + task template + needs), so new ones plug
// in with Register and appear in the CLI and TUI without touching callers.
package recipe

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/policy"
)

// Output is where a recipe's result goes.
type Output string

const (
	// Answer is shown to the user (stdout, TUI) or saved with -o.
	Answer Output = "answer"
	// Apply changes the target itself (needs a write policy).
	Apply Output = "apply"
	// Wiki stores the result in the local wiki.
	Wiki Output = "wiki"
)

// Group sorts commands by what they do with data. Every recipe and every
// CLI command belongs to exactly one group.
type Group string

const (
	// Read is input-reading: reads and processes, prints an analysis.
	Read Group = "read"
	// Write is output-writing: produces an artifact or stores something.
	Write Group = "write"
	// Exec is managing-execution: runs, configures and manages things.
	Exec Group = "exec"
)

// Groups lists the groups in display order.
func Groups() []Group { return []Group{Read, Write, Exec} }

// Runner values. A recipe without a Runner is asked as one message.
const (
	RunAsk   = "ask"
	RunAgent = "agent"
	// RunChain is a prefix: "chain:NAME" runs the WrAPI chain NAME.
	RunChain = "chain:"
)

// Recipe describes one task.
type Recipe struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	// Instructions are added to the base role for this recipe.
	Instructions string `json:"-"`
	// Task is the prompt template: {{name}}, {{kind}}, {{input}}, {{question}}.
	Task string `json:"-"`
	// Focus names skill sections to keep first when space is short.
	Focus []string `json:"-"`
	// Question: "required", "optional" or "" (none).
	Question string       `json:"question,omitempty"`
	Needs    policy.Level `json:"needs"`
	Output   Output       `json:"output"`
	// Group is the command group (read, write, exec).
	Group Group `json:"group"`
	// Runner says how the provider carries the recipe out: "" or "ask" (one
	// message), "agent" (an agent working on the target directory) or
	// "chain:NAME" (a WrAPI chain). The engine falls back to ask when the
	// provider cannot run agents or chains.
	Runner string `json:"runner,omitempty"`
	// Format hints the file extension of the result (md, 1.md, zsh, …).
	Format string `json:"format,omitempty"`
	// Ready is false for recipes whose contract exists but whose engine
	// side is not implemented yet.
	Ready bool `json:"ready"`
}

var registry = map[string]Recipe{}

// Register adds or replaces a recipe. A recipe without a group is Read,
// or Write when its output is not just an answer.
func Register(r Recipe) {
	if r.Group == "" {
		r.Group = Read
		if r.Output != Answer && r.Output != "" {
			r.Group = Write
		}
	}
	registry[r.Name] = r
}

// ChainName returns the chain of a "chain:NAME" runner.
func (r Recipe) ChainName() (string, bool) {
	n, ok := strings.CutPrefix(r.Runner, RunChain)
	n = strings.TrimSpace(n)
	return n, ok && n != ""
}

// Get returns a recipe by name.
func Get(name string) (Recipe, bool) {
	r, ok := registry[strings.ToLower(strings.TrimSpace(name))]
	return r, ok
}

// MustGet returns a recipe or an error listing the known ones.
func MustGet(name string) (Recipe, error) {
	if r, ok := Get(name); ok {
		return r, nil
	}
	return Recipe{}, fmt.Errorf("unknown recipe %q (known: %s)", name, strings.Join(Names(), ", "))
}

// All returns every recipe sorted by name.
func All() []Recipe {
	out := make([]Recipe, 0, len(registry))
	for _, r := range registry {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Names lists recipe names.
func Names() []string {
	var n []string
	for _, r := range All() {
		n = append(n, r.Name)
	}
	return n
}

// TaskText fills the task template.
func (r Recipe) TaskText(name, kind, input, question string) string {
	q := strings.TrimSpace(question)
	t := r.Task
	if q == "" {
		t = strings.ReplaceAll(t, "{{question}}", "")
	}
	t = strings.NewReplacer("{{name}}", name, "{{kind}}", kind, "{{input}}", input, "{{question}}", q).Replace(t)
	return strings.TrimSpace(t)
}
