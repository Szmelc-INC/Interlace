package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/policy"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/skill"
	"github.com/Szmelc-INC/Interlace/internal/target"
	"github.com/Szmelc-INC/Interlace/internal/wiki"
)

// project makes a temp Go project with a README, a secret and a nested dir.
func project(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(d, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Demo\n\nCodename MARKER-123.\n")
	write("go.mod", "module demo\n\ngo 1.26\n")
	write("main.go", "package main\nfunc main(){}\n")
	write(".env", "API_KEY=supersecret\n")
	write("secrets.json", `{"k":"supersecret"}`)
	write("node_modules/x/README.md", "ignored")
	write(".interlace/skills/demo/SKILL.md", "---\nname: demo\ndescription: The demo project.\nmetadata:\n  match-names: \""+filepath.Base(d)+"\"\n---\n## Usage\nRun it.\n")
	return d
}

func newEngine(t *testing.T, cwd string, pol string) *Engine {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	c := config.Default()
	c.Provider, c.Policy = "dry", pol
	e, err := New(c, cwd)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRunEndToEndDry(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read")
	res, err := e.Run(context.Background(), Job{Recipe: "ask", Input: d, Question: "what is the codename?"})
	if err != nil {
		t.Fatal(err)
	}
	tg := res.Plan.Target
	if tg.Kind != target.KindDir || tg.FileCount != 5 {
		t.Fatalf("target: kind=%s files=%d %v", tg.Kind, tg.FileCount, tg.Files)
	}
	txt := res.Answer.Text
	for _, want := range []string{"MARKER-123", "what is the codename?", "Skill: demo", "Skill: go-project", "go-module"} {
		if !strings.Contains(txt, want) {
			t.Errorf("composed request lacks %q", want)
		}
	}
	if strings.Contains(txt, "supersecret") || strings.Contains(txt, "ignored") {
		t.Error("secret or skipped dir leaked into the context")
	}
	if res.Plan.Matches[0].Skill.Name != "demo" {
		t.Errorf("project skill should rank first, got %s", res.Plan.Matches[0].Skill.Name)
	}
}

func TestBudgetRespected(t *testing.T) {
	d := project(t)
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte(strings.Repeat("lorem ipsum ", 3000)), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t, d, "read")
	e.Config.MaxChars = 3000
	pl, err := e.Plan(context.Background(), Job{Recipe: "explain", Input: d})
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Prompt.Context) > 3000 || !pl.Prompt.Truncated {
		t.Fatalf("context %d chars, truncated=%v", len(pl.Prompt.Context), pl.Prompt.Truncated)
	}
}

func TestPolicyAndStubs(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read")
	_, err := e.Run(context.Background(), Job{Recipe: "edit", Input: d, Question: "x"})
	var de *policy.DeniedError
	if !errors.As(err, &de) || de.Need != policy.Write {
		t.Fatalf("edit under read policy: want DeniedError, got %v", err)
	}
	e.Policy = policy.Write
	if pl, err := e.Plan(context.Background(), Job{Recipe: "edit", Input: d, Question: "x"}); err != nil || pl.Runner != "ask" || pl.Note == "" {
		t.Fatalf("edit on a provider without agents falls back to ask: %q %v", pl.Runner, err)
	}
	if _, err := e.Run(context.Background(), Job{Recipe: "ask", Input: d}); err == nil {
		t.Fatal("ask without question should fail")
	}
	if _, err := e.Run(context.Background(), Job{Recipe: "nope", Input: d}); err == nil {
		t.Fatal("unknown recipe should fail")
	}
}

func TestWikiAndSave(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read") // storing in Interlace's own data dir is not a write to the target
	ctx := context.Background()
	res, err := e.Run(ctx, Job{Recipe: "wiki", Input: d})
	if err != nil {
		t.Fatal(err)
	}
	slug := wiki.Slug(res.Plan.Target)
	if res.Saved == nil || res.Saved.Slug != slug || res.Saved.File != slug+"/wiki.md" {
		t.Fatalf("wiki recipe saved: %+v", res.Saved)
	}
	res, err = e.Run(ctx, Job{Recipe: "explain", Input: d, Save: true})
	if err != nil || res.Saved == nil || res.Saved.Recipe != "explain" {
		t.Fatalf("explain --save: %+v %v", res.Saved, err)
	}
	if res, err := e.Run(ctx, Job{Recipe: "tldr", Input: d}); err != nil || res.Saved != nil {
		t.Fatalf("tldr without save must not store: %+v %v", res.Saved, err)
	}
	root := filepath.Join(os.Getenv("XDG_DATA_HOME"), "interlace", "wiki")
	for _, f := range []string{"index.json", slug + "/wiki.md", slug + "/explain.md", slug + "/target.json"} {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	all, err := e.Wiki.List()
	if err != nil || len(all) != 2 {
		t.Fatalf("index: %+v %v", all, err)
	}
	text, _, err := e.Wiki.Get(slug, "explain")
	if err != nil || !strings.Contains(text, "MARKER-123") {
		t.Fatalf("stored page: %v %.80q", err, text)
	}
}

func TestForcedAndNoSkills(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read")
	pl, err := e.Plan(context.Background(), Job{Recipe: "explain", Input: d, NoSkills: true, Skills: []string{"wrapi"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Matches) != 1 || pl.Matches[0].Skill.Name != "wrapi" {
		t.Fatalf("matches: %+v", pl.Matches)
	}
	if _, err := e.Plan(context.Background(), Job{Recipe: "explain", Input: d, Skills: []string{"missing"}}); err == nil {
		t.Fatal("unknown forced skill should fail")
	}
}

func TestSkillParse(t *testing.T) {
	s, err := skill.Parse([]byte("---\nname: a-b\ndescription: d\nmetadata:\n  match-files: [x.toml, \"*.ini\"]\n  priority: 5\n---\n## Usage\nu\n## Rules\nr\n"), "f", "src")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.List("match-files"); len(got) != 2 || got[1] != "*.ini" || s.Priority() != 5 {
		t.Fatalf("metadata: %v %d", got, s.Priority())
	}
	if c := s.Compact(35, "rules"); !strings.Contains(c, "## Rules") || strings.Contains(c, "## Usage") {
		t.Fatalf("compact should keep the focused section first within budget: %q", c)
	}
	if _, err := skill.Parse([]byte("---\nname: Bad Name\n---\n"), "f", "src"); err == nil {
		t.Fatal("invalid name should fail")
	}
	if _, err := skill.Parse([]byte("---\nname: x\n"), "f", "src"); err == nil {
		t.Fatal("unclosed frontmatter should fail")
	}
	if s, err := skill.Parse([]byte("# Title line\nbody"), "plain", "src"); err != nil || s.Name != "plain" || s.Description != "Title line" {
		t.Fatalf("plain markdown: %v %+v", err, s)
	}
}

// limited is a provider with a prompt limit that rejects the first ask.
type limited struct {
	max, rejects int
	contexts     []int
}

func (l *limited) Name() string { return "limited" }
func (l *limited) Drivers(context.Context) ([]provider.Driver, error) {
	return nil, nil
}
func (l *limited) MaxPrompt(context.Context, string) int { return l.max }
func (l *limited) Ask(_ context.Context, r provider.Request) (provider.Answer, error) {
	l.contexts = append(l.contexts, len(r.Context))
	if l.rejects > 0 {
		l.rejects--
		have := len(r.Role) + len(r.Context) + 2000
		return provider.Answer{}, &provider.TooLongError{Have: have, Max: have - 1000, Msg: "too long"}
	}
	return provider.Answer{Text: "ok"}, nil
}

func TestPromptLimit(t *testing.T) {
	d := project(t)
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte(strings.Repeat("lorem ipsum ", 3000)), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t, d, "read")
	l := &limited{max: 6000, rejects: 1}
	e.Provider = l
	pl, err := e.Plan(context.Background(), Job{Recipe: "explain", Input: d})
	if err != nil {
		t.Fatal(err)
	}
	if total := len(pl.Prompt.Role) + len(pl.Prompt.Context) + len(pl.Prompt.Task); total > 6000-limitReserve {
		t.Fatalf("plan ignores the driver limit: %d chars", total)
	}
	res, err := e.Execute(context.Background(), pl)
	if err != nil || res.Answer.Text != "ok" {
		t.Fatalf("retry after 413 failed: %v", err)
	}
	if len(l.contexts) != 2 || l.contexts[1] >= l.contexts[0]-1000 {
		t.Fatalf("second ask should be shorter by the excess: %v", l.contexts)
	}
	l.rejects = 5
	if _, err := e.Execute(context.Background(), pl); err == nil {
		t.Fatal("a second 413 must surface, not loop")
	}
}

func TestHistoryRecorded(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read")
	if e.History == nil {
		t.Fatal("history is on by default")
	}
	if _, err := e.Run(context.Background(), Job{Recipe: "ask", Input: d, Question: "codename?"}); err != nil {
		t.Fatal(err)
	}
	_, _ = e.Run(context.Background(), Job{Recipe: "edit", Input: d, Question: "x"}) // denied under read: not recorded
	rs, err := e.History.List(history.Filter{})
	if err != nil || len(rs) != 1 {
		t.Fatalf("want 1 record, got %d (%v)", len(rs), err)
	}
	r := rs[0]
	if r.Recipe != "ask" || r.Group != "read" || r.Question != "codename?" || r.Provider != "dry" || !r.OK() || r.Answer == "" || r.Chars == 0 {
		t.Fatalf("record: %+v", r)
	}
	for name, want := range map[string]recipe.Group{"ask": recipe.Read, "tldr": recipe.Write, "wiki": recipe.Write, "edit": recipe.Write} {
		if r, _ := recipe.Get(name); r.Group != want {
			t.Errorf("recipe %s group %q, want %q", name, r.Group, want)
		}
	}
}

// runnerProv records agent and chain specs.
type runnerProv struct {
	limited
	agent provider.AgentSpec
	chain provider.ChainSpec
}

func (p *runnerProv) RunAgent(_ context.Context, s provider.AgentSpec, on provider.OnEvent) (provider.Answer, error) {
	p.agent = s
	if on != nil {
		on(provider.Event{Type: "action", Tool: "read"})
	}
	return provider.Answer{Text: "agent done", Run: "agent-1"}, nil
}

func (p *runnerProv) Chains(context.Context) ([]provider.ChainInfo, error) { return nil, nil }
func (p *runnerProv) ShowChain(context.Context, string) (string, error)    { return "", nil }
func (p *runnerProv) RunChain(_ context.Context, s provider.ChainSpec, _ provider.OnEvent) (provider.Answer, error) {
	p.chain = s
	return provider.Answer{Text: "chain done"}, nil
}

func TestRunnerDispatch(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "write")
	p := &runnerProv{}
	e.Provider = p
	ctx := context.Background()

	var events int
	res, err := e.Run(ctx, Job{Recipe: "agent", Input: d, Question: "add a flag", OnEvent: func(provider.Event) { events++ }})
	if err != nil || res.Answer.Text != "agent done" || res.Plan.Runner != "agent" || events != 1 {
		t.Fatalf("agent: %+v %v events=%d", res.Plan.Runner, err, events)
	}
	if p.agent.Dir != d || p.agent.ReadOnly || !p.agent.NoRun || p.agent.Net || p.agent.Task != "add a flag" || p.agent.Role == "" {
		t.Fatalf("agent spec under write: %+v", p.agent)
	}

	res, err = e.Run(ctx, Job{Recipe: "explain", Input: d, Runner: "chain:council", Steering: provider.Steering{Role: "reviewer"}})
	if err != nil || res.Answer.Text != "chain done" {
		t.Fatalf("chain: %v", err)
	}
	if p.chain.Name != "council" || p.chain.Dir != d || !p.chain.Write || p.chain.Role != "reviewer" || !strings.Contains(p.chain.Input, "MARKER-123") {
		t.Fatalf("chain spec: %+v", p.chain)
	}

	if _, err := e.Plan(ctx, Job{Recipe: "explain", Input: d, Runner: "bogus"}); err == nil {
		t.Fatal("unknown runner accepted")
	}

	// A provider without the capability falls back to ask.
	dry := newEngine(t, d, "read")
	pl, err := dry.Plan(ctx, Job{Recipe: "agent", Input: d, Question: "x"})
	if err != nil || pl.Runner != "ask" || pl.Note == "" {
		t.Fatalf("fallback: %q %q %v", pl.Runner, pl.Note, err)
	}
	for lvl, want := range map[policy.Level][3]bool{policy.Read: {true, true, false}, policy.Exec: {false, false, false}, policy.Full: {false, false, true}} {
		ro, nr, net := AgentPermissions(lvl)
		if [3]bool{ro, nr, net} != want {
			t.Errorf("permissions %s: %v %v %v", lvl, ro, nr, net)
		}
	}
}

func TestAnswerLanguage(t *testing.T) {
	d := project(t)
	e := newEngine(t, d, "read")
	ctx := context.Background()
	for setting, want := range map[string]string{"pl": "Write the answer in Polish", "Klingon": "Write the answer in Klingon", "auto": "", "": ""} {
		e.Config.AnswerLanguage = setting
		pl, err := e.Plan(ctx, Job{Recipe: "explain", Input: d})
		if err != nil {
			t.Fatal(err)
		}
		has := strings.Contains(pl.Prompt.Role, "Write the answer in")
		if (want == "") == has || (want != "" && !strings.Contains(pl.Prompt.Role, want)) {
			t.Errorf("answer_language %q: role %q", setting, pl.Prompt.Role)
		}
	}
}
