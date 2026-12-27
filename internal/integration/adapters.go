package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// The built-in adapters. Every call here is read-only and local: no
// `probe`, `auth check`, `scan` or other command that reaches upstream,
// spends quota or touches credentials.
func init() {
	Register(adapter{"wrapi", "WrAPI (web AIs)", "wrapi", probeWrAPI})
	Register(adapter{"szmelc-router", "szmelc-router (LLM router)", "szmelc-router", probeRouter})
	Register(adapter{"agentic", "agentic (agents and providers)", "agentic", probeAgentic})
	Register(adapter{"szmelc", "Szmelc Core", "szmelc", probeSzmelc})
	Register(adapter{"szmelc-code", "szmelc-code (code harness)", "szmelc-code", probeSzmelcCode})
}

type adapter struct {
	id, title, program string
	probe              func(ctx context.Context, st *Status) error
}

func (a adapter) ID() string                                  { return a.id }
func (a adapter) Title() string                               { return a.title }
func (a adapter) Program() string                             { return a.program }
func (a adapter) Probe(ctx context.Context, st *Status) error { return a.probe(ctx, st) }

// version runs PROGRAM ARGS and takes the token after "version", else the
// last token of the first line ("szmelc 0.12.1" → "0.12.1").
func version(ctx context.Context, st *Status, args ...string) {
	out, err := Run(ctx, st.Program, args...)
	if err != nil {
		return
	}
	f := strings.Fields(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0])
	for i, w := range f {
		if w == "version" && i+1 < len(f) {
			st.Version = f[i+1]
			return
		}
	}
	if len(f) > 0 {
		st.Version = f[len(f)-1]
	}
}

func runJSON(ctx context.Context, v any, name string, args ...string) error {
	out, err := Run(ctx, name, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("%s %s: bad JSON: %v", name, strings.Join(args, " "), err)
	}
	return nil
}

// counts renders a state histogram: "5 ok, 1 lean".
func counts(states []string) string {
	n := map[string]int{}
	for _, s := range states {
		if s == "" {
			s = "unknown"
		}
		n[s]++
	}
	keys := make([]string, 0, len(n))
	for k := range n {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return n[keys[i]] > n[keys[j]] || n[keys[i]] == n[keys[j]] && keys[i] < keys[j] })
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d %s", n[k], k))
	}
	return strings.Join(parts, ", ")
}

func probeWrAPI(ctx context.Context, st *Status) error {
	version(ctx, st, "version")
	var s struct {
		Server struct {
			Status  string `json:"status"`
			Browser string `json:"browser"`
			Model   string `json:"model"`
			Mode    string `json:"mode"`
		} `json:"server"`
		Service  string `json:"service"`
		Sessions int    `json:"sessions"`
	}
	st.Actions = []Action{
		{"status", []string{"wrapi", "status"}, "service, browser and sessions"},
		{"drivers", []string{"wrapi", "drivers"}, "web AI drivers and their health"},
		{"start", []string{"wrapi", "daemon", "start"}, "start the server in the background"},
	}
	if err := runJSON(ctx, &s, st.Program, "status", "--json"); err != nil {
		return err
	}
	st.add("server", s.Server.Status)
	st.add("browser", s.Server.Browser)
	st.add("service", s.Service)
	st.add("model", s.Server.Model)
	st.add("sessions", fmt.Sprint(s.Sessions))
	var ds []struct {
		ID    string `json:"id"`
		WrAPI struct {
			Excluded string `json:"excluded"`
			Status   string `json:"status"`
		} `json:"wrapi"`
	}
	pool := 0
	if err := runJSON(ctx, &ds, st.Program, "drivers", "--json"); err == nil {
		var states []string
		for _, d := range ds {
			if d.WrAPI.Excluded == "" {
				pool++
				states = append(states, orStr(d.WrAPI.Status, "ready"))
			}
		}
		st.add("drivers", fmt.Sprintf("%d known, %d in the pool (%s)", len(ds), pool, counts(states)))
	}
	if s.Server.Status != "ok" {
		st.State = Warn
		st.Summary = "server " + orStr(s.Server.Status, "down") + ", service " + orStr(s.Service, "unknown")
		return nil
	}
	st.Summary = fmt.Sprintf("server ok, browser %s, %d drivers in the pool, %d sessions", orStr(s.Server.Browser, "?"), pool, s.Sessions)
	return nil
}

func probeRouter(ctx context.Context, st *Status) error {
	version(ctx, st, "--version")
	st.Actions = []Action{
		{"usage", []string{"szmelc-router", "usage"}, "usage and limits per provider"},
		{"route", []string{"szmelc-router", "route", "PROMPT"}, "what the task router would pick (no upstream call)"},
		{"env", []string{"szmelc-router", "env"}, "environment that points OpenAI tools at the router"},
	}
	var ps []struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if err := runJSON(ctx, &ps, st.Program, "--json", "providers", "list"); err != nil {
		return err
	}
	var kinds []string
	for _, p := range ps {
		kinds = append(kinds, p.Kind)
	}
	st.add("providers", fmt.Sprintf("%d (%s)", len(ps), counts(kinds)))
	var m struct {
		Mode string `json:"mode"`
	}
	if err := runJSON(ctx, &m, st.Program, "--json", "mode"); err == nil {
		st.add("mode", m.Mode)
	}
	st.Summary = fmt.Sprintf("%d providers, mode %s", len(ps), orStr(m.Mode, "?"))
	return nil
}

func probeAgentic(ctx context.Context, st *Status) error {
	version(ctx, st, "--version")
	st.Actions = []Action{
		{"status", []string{"agentic", "status"}, "budget, providers, sessions"},
		{"budget", []string{"agentic", "budget", "plan"}, "Claude usage windows and agent plan"},
		{"tui", []string{"agentic", "tui"}, "full-screen dashboard"},
	}
	var ps []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	if err := runJSON(ctx, &ps, st.Program, "--json", "provider", "list"); err != nil {
		return err
	}
	var states, list []string
	for _, p := range ps {
		states = append(states, p.State)
		list = append(list, p.Name+" "+orStr(p.State, "?"))
	}
	st.add("providers", strings.Join(list, ", "))
	st.Summary = fmt.Sprintf("%d providers (%s)", len(ps), counts(states))
	return nil
}

func probeSzmelc(ctx context.Context, st *Status) error {
	version(ctx, st, "--version")
	st.Actions = []Action{
		{"agent", []string{"szmelc", "agent"}, "the agent toolkit and how to reach each part"},
		{"doctor", []string{"szmelc", "agent", "doctor"}, "live check of the agent parts"},
		{"scan", []string{"szmelc", "scan"}, "installed Szmelc software and updates"},
	}
	var parts []struct {
		Part  string `json:"part"`
		State string `json:"state"`
	}
	if err := runJSON(ctx, &parts, st.Program, "agent", "--json"); err != nil {
		return err
	}
	var states, down []string
	for _, p := range parts {
		states = append(states, p.State)
		st.add(p.Part, p.State)
		if p.State != "ready" {
			down = append(down, p.Part)
		}
	}
	st.Summary = fmt.Sprintf("agent toolkit: %d parts (%s)", len(parts), counts(states))
	if len(down) > 0 {
		st.State = Warn
		st.Summary += "; not ready: " + strings.Join(down, ", ")
	}
	return nil
}

func probeSzmelcCode(ctx context.Context, st *Status) error {
	version(ctx, st, "--version")
	st.Actions = []Action{
		{"profiles", []string{"szmelc-code", "profile", "list"}, "profiles (harness presets)"},
		{"run", []string{"szmelc-code", "-p", "PROMPT"}, "one non-interactive run"},
	}
	out, err := Run(ctx, st.Program, "profile", "list")
	if err != nil {
		return err
	}
	var names []string
	active := ""
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Templates") {
			break
		}
		if !strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "* ") {
			continue
		}
		f := strings.Fields(strings.TrimPrefix(l, "* "))
		if len(f) == 0 {
			continue
		}
		names = append(names, f[0])
		if strings.HasPrefix(l, "* ") {
			active = f[0]
		}
	}
	st.add("active profile", active)
	st.add("profiles", strings.Join(names, ", "))
	st.Summary = fmt.Sprintf("profile %s, %d profiles", orStr(active, "?"), len(names))
	return nil
}

func orStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
