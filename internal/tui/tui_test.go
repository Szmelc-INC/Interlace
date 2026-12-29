package tui

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/integration"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// drain runs commands concurrently, the way the program loop does, feeding
// their messages back until nothing arrives for a moment (ticks and blinks
// are dropped; a slow tick is simply abandoned).
func drain(t *testing.T, m *model, c tea.Cmd) {
	t.Helper()
	msgs := make(chan tea.Msg, 256)
	run := func(c tea.Cmd) {
		if c != nil {
			go func() { msgs <- c() }()
		}
	}
	run(c)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg := <-msgs:
			switch msg := msg.(type) {
			case tea.BatchMsg:
				for _, b := range msg {
					run(b)
				}
			case listMsg, docMsg, inspectMsg, integrationsMsg, resultMsg, deepMsg, eventMsg, actionMsg, refreshMsg:
				_, nc := m.Update(msg)
				run(nc)
			}
		case <-time.After(150 * time.Millisecond):
			return
		case <-deadline:
			t.Fatal("drain: no quiet moment in 10s")
		}
	}
}

func isolate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("TLDR_CACHE_DIR", t.TempDir())
	t.Setenv("NO_COLOR", "1")
}

func TestLibraryView(t *testing.T) {
	isolate(t)
	c := config.Default()
	c.Provider = "dry"
	dir := t.TempDir()
	e, err := engine.New(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := e.Run(ctx, engine.Job{Recipe: "ask", Input: dir, Question: "zebra question"}); err != nil {
		t.Fatal(err)
	}
	m := newModel(ctx, e, dir)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyF3})
	if m.view != viewLibrary {
		t.Fatal("f3 should open the library")
	}
	drain(t, m, cmd)
	out := m.View()
	for _, want := range []string{"Library", "Sources", "History", "zebra question"} {
		if !strings.Contains(out, want) {
			t.Fatalf("library view lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(m.lib.doc.Markdown, "zebra question") {
		t.Fatalf("preview not loaded: %q", m.lib.doc.Markdown)
	}

	// Walk the sources to recipes, then filter by typing.
	for i := 0; i < len(m.lib.sources) && m.lib.sources[m.lib.src].ID() != "recipes"; i++ {
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRight})
		drain(t, m, cmd)
	}
	if m.lib.sources[m.lib.src].ID() != "recipes" {
		t.Fatalf("source: %s", m.lib.sources[m.lib.src].ID())
	}
	for _, r := range "tldr" {
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		drain(t, m, cmd)
	}
	if len(m.lib.items) != 1 || m.lib.items[0].ID != "tldr" || !strings.Contains(m.lib.doc.Markdown, "tldr") {
		t.Fatalf("filter: %+v doc=%q", m.lib.items, m.lib.doc.Title)
	}

	// ctrl+o takes the item to the chat with its recipe.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	drain(t, m, cmd)
	if m.view != viewChat || m.recipe != "tldr" {
		t.Fatalf("use in chat: view=%d recipe=%s", m.view, m.recipe)
	}

	// :settings and :history commands.
	m.in.SetValue(":settings")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drain(t, m, cmd)
	if m.view != viewSettings || !strings.Contains(m.View(), "keys.palette") {
		t.Fatal(":settings")
	}
	m.in.SetValue(":history")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drain(t, m, cmd)
	if m.view != viewLibrary || m.lib.sources[m.lib.src].ID() != "history" {
		t.Fatal(":history")
	}
	// Narrow terminals show the list, enter opens the preview full screen.
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 30})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.lib.full || !strings.Contains(m.View(), "zebra") {
		t.Fatal("full preview")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.lib.full {
		t.Fatal("esc closes the preview")
	}
}

// runsProv is a provider with agents and run management.
type runsProv struct {
	status  string
	stopped string
}

func (p *runsProv) Name() string { return "fake" }
func (p *runsProv) Ask(context.Context, provider.Request) (provider.Answer, error) {
	return provider.Answer{Text: "asked"}, nil
}
func (p *runsProv) Drivers(context.Context) ([]provider.Driver, error) { return nil, nil }
func (p *runsProv) RunAgent(_ context.Context, s provider.AgentSpec, on provider.OnEvent) (provider.Answer, error) {
	on(provider.Event{Type: "action", Step: "1", Tool: "read", Arg: "go.mod", OK: true})
	on(provider.Event{Type: "result", Step: "1", OK: true, Text: "module demo"})
	return provider.Answer{Text: "AGENT FINISHED"}, nil
}
func (p *runsProv) Runs(context.Context) ([]provider.RunInfo, error) {
	return []provider.RunInfo{{ID: "agent-7", Kind: "agent", Status: p.status, Title: "long task", Step: 3}}, nil
}
func (p *runsProv) RunLog(context.Context, string, string, int) ([]provider.Event, error) {
	return []provider.Event{{Type: "action", Step: "1", Tool: "edit", Arg: "main.go", OK: true}}, nil
}
func (p *runsProv) StopRun(_ context.Context, kind, id string) error {
	p.stopped, p.status = kind+"/"+id, "stopped"
	return nil
}
func (p *runsProv) ResumeRun(context.Context, string, string) error { return nil }

func TestRunsAndAgentChat(t *testing.T) {
	isolate(t)
	c := config.Default()
	c.Provider = "dry"
	dir := t.TempDir()
	e, err := engine.New(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	p := &runsProv{status: "running"}
	e.Provider = p
	ctx := context.Background()
	m := newModel(ctx, e, dir)
	drain(t, m, m.Init())
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	// :runs opens the runs source; the running item offers ctrl+x.
	m.in.SetValue(":runs")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drain(t, m, cmd)
	if m.lib.sources[m.lib.src].ID() != "runs" || len(m.lib.items) != 1 {
		t.Fatalf("runs source: %s %+v", m.lib.sources[m.lib.src].ID(), m.lib.items)
	}
	if !strings.Contains(m.View(), "ctrl+x stop") || !strings.Contains(m.lib.doc.Markdown, "main.go") {
		t.Fatalf("hints/log:\n%s", m.View())
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	drain(t, m, cmd)
	if p.stopped != "agent/agent-7" || m.lib.items[0].Tag != "stopped" {
		t.Fatalf("stop: %q %+v", p.stopped, m.lib.items)
	}

	// The agent runs from the chat with its events streamed.
	m.in.SetValue(":policy write")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.in.SetValue(":agent check the module")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drain(t, m, cmd)
	if m.view != viewChat || m.busy || !strings.HasPrefix(m.doc, "AGENT FINISHED") || !strings.Contains(m.doc, "Steps") || len(m.progress) != 2 {
		t.Fatalf("agent chat: view=%d busy=%v doc=%q progress=%v", m.view, m.busy, m.doc, m.progress)
	}
	if !strings.Contains(m.progress[0], "read") || !strings.Contains(m.View(), "write") {
		t.Fatalf("progress/policy: %v", m.progress)
	}
	m.in.SetValue(":runner nope")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.errMsg == "" {
		t.Fatal("bad runner accepted")
	}
	m.in.SetValue(":runner chain:council")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.runLabel() != "chain:council" || !strings.Contains(m.View(), "chain:council") {
		t.Fatal(":runner")
	}
}

// TestRebindKey: a key bound in the config opens the palette, the old one
// no longer does; :set rebinds live; one-character keys wait for an empty
// input line.
func TestRebindKey(t *testing.T) {
	isolate(t)
	if err := config.Set(config.UserFile(), "keys.palette", "f9", false); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.Provider = "dry"
	e, err := engine.New(c, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), e, ".")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.over == palette {
		t.Fatal("tab still opens the palette")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyF9})
	if m.over != palette {
		t.Fatal("f9 does not open the palette")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Scroll keys still edit the input line in Chat.
	m.in.SetValue("abc")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.in.Value() != "" {
		t.Fatalf("ctrl+u did not reach the input: %q", m.in.Value())
	}

	m.in.SetValue(":set keys.help x")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.errMsg != "" || m.e.Config.Keys["help"][0] != "x" {
		t.Fatalf(":set did not rebind: err=%q keys=%v", m.errMsg, m.e.Config.Keys["help"])
	}
	m.in.SetValue("e")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if m.over == help || m.in.Value() != "ex" {
		t.Fatalf("x fired while typing: over=%d input=%q", m.over, m.in.Value())
	}
	m.in.SetValue("")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if m.over != help || !strings.Contains(m.View(), "rebind") {
		t.Fatal("x on an empty line does not open the help")
	}
}

func TestIntegrationsCommand(t *testing.T) {
	isolate(t)
	old := integration.LookPath
	t.Cleanup(func() { integration.LookPath = old })
	integration.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	c := config.Default()
	c.Provider = "dry"
	dir := t.TempDir()
	e, err := engine.New(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), e, dir)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drain(t, m, m.command(":integrations"))
	if !strings.Contains(m.doc, "| wrapi | missing |") || !strings.Contains(m.doc, "| szmelc-code | missing |") {
		t.Fatalf("doc:\n%s", m.doc)
	}
}
