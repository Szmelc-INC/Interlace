// Package integration is the contract between Interlace and the other Szmelc
// tools (wrapi, szmelc-router, agentic, szmelc, szmelc-code). Each tool gets
// one adapter that self-registers; front ends call only All/Get/Markdown.
//
// The contract is frozen as: Detect (is the program on PATH), Status (a
// read-only probe of the tool's own CLI, never upstream or paid calls) and
// Actions (commands the user can run next; data only, never executed here).
// Programs run without a shell, with a timeout and NO_COLOR=1.
package integration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

// State is the health of one integration.
type State string

const (
	OK      State = "ok"      // installed and answering
	Warn    State = "warn"    // installed, but some part is down or degraded
	Missing State = "missing" // program not on PATH
	Error   State = "error"   // installed, but the probe failed
)

// Action is a command the user can run to go further. Interlace only shows it.
type Action struct {
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Help string   `json:"help"`
}

// Detail is one labelled fact from a probe, kept in probe order.
type Detail struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Status is what one probe found.
type Status struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Program string   `json:"program"`
	State   State    `json:"state"`
	Path    string   `json:"path,omitempty"`
	Version string   `json:"version,omitempty"`
	Summary string   `json:"summary"`
	Details []Detail `json:"details,omitempty"`
	Actions []Action `json:"actions,omitempty"`
	Error   string   `json:"error,omitempty"`
}

func (s *Status) add(k, v string) {
	if v != "" {
		s.Details = append(s.Details, Detail{k, v})
	}
}

// Integration is one adapter. Probe fills st (ID, Title, Program, Path are
// already set) and may only run read-only commands through Run.
type Integration interface {
	ID() string
	Title() string
	Program() string
	Probe(ctx context.Context, st *Status) error
}

// Runner runs a program without a shell and returns its stdout.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

var (
	// Run is the runner adapters use; tests replace it.
	Run Runner = execRun
	// LookPath finds a program; tests replace it.
	LookPath = exec.LookPath
	// Timeout bounds one whole probe.
	Timeout = 5 * time.Second

	registry []Integration
)

// Register adds an adapter; adapters call it from init.
func Register(i Integration) { registry = append(registry, i) }

// IDs lists the registered adapters in registration order.
func IDs() []string {
	var out []string
	for _, i := range registry {
		out = append(out, i.ID())
	}
	return out
}

func execRun(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		return out.Bytes(), fmt.Errorf("%s %s: timed out", name, strings.Join(args, " "))
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return out.Bytes(), fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, msg)
	}
	return out.Bytes(), nil
}

// Check probes one adapter: detect, then its read-only status.
func Check(ctx context.Context, i Integration) Status {
	st := Status{ID: i.ID(), Title: i.Title(), Program: i.Program()}
	p, err := LookPath(i.Program())
	if err != nil {
		st.State = Missing
		st.Summary = "not installed (" + i.Program() + " not on PATH)"
		return st
	}
	st.Path = p
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := i.Probe(ctx, &st); err != nil {
		st.State, st.Error = Error, err.Error()
		if st.Summary == "" {
			st.Summary = "probe failed"
		}
	} else if st.State == "" {
		st.State = OK
	}
	return st
}

// ErrUnknown is returned by All for an id no adapter has.
var ErrUnknown = errors.New("unknown integration")

// All probes the given adapters (all when ids is empty) in parallel and
// returns their status in registration order.
func All(ctx context.Context, ids ...string) ([]Status, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.ToLower(id)] = true
	}
	var sel []Integration
	for _, i := range registry {
		if len(want) == 0 || want[i.ID()] {
			sel = append(sel, i)
			delete(want, i.ID())
		}
	}
	if len(want) > 0 {
		var bad []string
		for id := range want {
			bad = append(bad, id)
		}
		sort.Strings(bad)
		return nil, fmt.Errorf("%w: %s (known: %s)", ErrUnknown, strings.Join(bad, ", "), strings.Join(IDs(), ", "))
	}
	out := make([]Status, len(sel))
	var wg sync.WaitGroup
	for n, i := range sel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[n] = Check(ctx, i)
		}()
	}
	wg.Wait()
	return out, nil
}

// Markdown renders statuses as one page, shared by the CLI and the TUI.
func Markdown(sts []Status) string {
	var b strings.Builder
	b.WriteString("# Integrations\n\n| integration | state | version | summary |\n|---|---|---|---|\n")
	for _, s := range sts {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", s.ID, s.State, dash(s.Version), cell(s.Summary))
	}
	for _, s := range sts {
		if s.State == Missing {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n", s.Title)
		if s.Path != "" {
			fmt.Fprintf(&b, "- **path**: `%s`\n", s.Path)
		}
		for _, d := range s.Details {
			fmt.Fprintf(&b, "- **%s**: %s\n", d.Key, d.Value)
		}
		if s.Error != "" {
			fmt.Fprintf(&b, "- **error**: %s\n", s.Error)
		}
		for _, a := range s.Actions {
			fmt.Fprintf(&b, "- `%s`: %s\n", strings.Join(a.Argv, " "), a.Help)
		}
	}
	return b.String()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return cell(s)
}

func cell(s string) string { return strings.ReplaceAll(s, "|", "/") }
