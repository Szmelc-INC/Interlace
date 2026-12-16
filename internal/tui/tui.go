// Package tui is the terminal UI front end. Like the CLI it only talks to
// engine.Engine.
//
// Keys: enter runs the current recipe with the input as question; ":" starts
// a command (:recipe NAME, :target PATH, :driver ID, :dry, :inspect,
// :skills, :recipes, :help, :q); ctrl+p or tab opens the palette; f1 or "?"
// (on an empty input) toggles help; pgup/pgdn scroll; esc closes overlays;
// ctrl+c quits.
package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/target"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

// Run opens the TUI on input.
func Run(ctx context.Context, e *engine.Engine, input string) error {
	m := newModel(ctx, e, input)
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	if err == tea.ErrProgramKilled && ctx.Err() != nil {
		return nil
	}
	return err
}

type overlay int

const (
	none overlay = iota
	help
	palette
)

type item struct{ name, desc, cmd string }

type model struct {
	ctx    context.Context
	e      *engine.Engine
	st     ui.Styles
	input  string // target input
	tgt    *target.Target
	recipe string
	driver string
	dry    bool

	in   textinput.Model
	vp   viewport.Model
	spin spinner.Model

	busy   bool
	cancel context.CancelFunc
	status string
	errMsg string
	doc    string // Markdown shown in the viewport
	w, h   int

	over   overlay
	items  []item
	cursor int
}

type inspectMsg struct {
	t   target.Target
	err error
}

type resultMsg struct {
	res engine.Result
	err error
	dur time.Duration
}

func newModel(ctx context.Context, e *engine.Engine, input string) *model {
	st := ui.New(e.Config.Theme, ui.ColorEnabled(false, os.Stdout))
	in := textinput.New()
	in.Placeholder = "ask anything about the target · : for commands · f1 help"
	in.Prompt = "› "
	in.PromptStyle = st.Accent
	in.Focus()
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = st.Accent
	m := &model{ctx: ctx, e: e, st: st, input: input, recipe: "ask", driver: e.Config.Driver,
		in: in, spin: sp, vp: viewport.New(80, 20)}
	m.doc = "# Interlace\n\nInspecting `" + input + "`…"
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.inspect())
}

func (m *model) inspect() tea.Cmd {
	in := m.input
	return func() tea.Msg {
		t, err := m.e.Inspect(m.ctx, in)
		return inspectMsg{t, err}
	}
}

func (m *model) runJob(question string) tea.Cmd {
	j := engine.Job{Recipe: m.recipe, Input: m.input, Question: question}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel, m.busy, m.errMsg = cancel, true, ""
	m.status = fmt.Sprintf("%s · %s", m.recipe, m.e.Provider.Name())
	dry, driver := m.dry, m.driver
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		defer cancel()
		start := time.Now()
		pl, err := m.e.Plan(ctx, j)
		if err != nil {
			return resultMsg{err: err}
		}
		if dry {
			md := fmt.Sprintf("# Role\n\n%s\n\n# Context\n\n%s\n\n# Task\n\n%s", pl.Prompt.Role, pl.Prompt.Context, pl.Prompt.Task)
			return resultMsg{res: engine.Result{Plan: pl, Answer: provider.Answer{Text: md, Driver: "dry"}}, dur: time.Since(start)}
		}
		pl.Job.Driver = driver
		res, err := m.e.Execute(ctx, pl)
		return resultMsg{res: res, err: err, dur: time.Since(start)}
	})
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.in.Width = max(10, m.w-6)
		m.vp.Width, m.vp.Height = m.w, max(3, m.h-4)
		m.render()
	case inspectMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.doc = "# Interlace\n\nCould not inspect `" + m.input + "`. Use `:target PATH`."
		} else {
			m.tgt = &msg.t
			m.doc = m.targetDoc()
		}
		m.render()
	case resultMsg:
		m.busy = false
		if msg.err != nil {
			if m.ctx.Err() == nil && msg.err != context.Canceled {
				m.errMsg = msg.err.Error()
			}
		} else {
			m.doc = msg.res.Answer.Text
			meta := []string{msg.res.Plan.Recipe.Name}
			if d := msg.res.Answer.Driver + msg.res.Answer.Model; d != "" {
				meta = append(meta, d)
			}
			meta = append(meta, msg.dur.Round(100*time.Millisecond).String())
			if len(msg.res.Plan.Prompt.Skills) > 0 {
				meta = append(meta, "skills: "+strings.Join(msg.res.Plan.Prompt.Skills, ","))
			}
			m.status = strings.Join(meta, " · ")
			m.render()
			m.vp.GotoTop()
		}
	case spinner.TickMsg:
		if m.busy {
			var c tea.Cmd
			m.spin, c = m.spin.Update(msg)
			cmds = append(cmds, c)
		}
	case tea.KeyMsg:
		if c, done := m.key(msg); done {
			return m, c
		}
	}
	var c tea.Cmd
	m.in, c = m.in.Update(msg)
	cmds = append(cmds, c)
	if m.over == palette {
		m.filter()
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "pgup", "pgdown", "ctrl+u", "ctrl+d", "up", "down":
			if m.over == none {
				m.vp, c = m.vp.Update(msg)
				cmds = append(cmds, c)
			}
		}
	} else if _, ok := msg.(tea.MouseMsg); ok {
		m.vp, c = m.vp.Update(msg)
		cmds = append(cmds, c)
	}
	return m, tea.Batch(cmds...)
}

// key handles keys that must not reach the text input. done=true stops
// further processing.
func (m *model) key(k tea.KeyMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "ctrl+c":
		if m.busy && m.cancel != nil {
			m.cancel()
			m.busy, m.status = false, "cancelled"
			return nil, true
		}
		return tea.Quit, true
	case "esc":
		if m.over != none {
			m.over = none
			m.in.SetValue("")
			return nil, true
		}
		if m.busy && m.cancel != nil {
			m.cancel()
			m.busy, m.status = false, "cancelled"
		}
		m.errMsg = ""
		return nil, true
	case "f1":
		m.toggle(help)
		return nil, true
	case "?":
		if m.in.Value() == "" {
			m.toggle(help)
			return nil, true
		}
	case "ctrl+p", "tab":
		m.toggle(palette)
		return nil, true
	}
	if m.over == palette {
		switch k.String() {
		case "up", "ctrl+k":
			m.cursor = max(0, m.cursor-1)
			return nil, true
		case "down", "ctrl+j":
			m.cursor = min(len(m.items)-1, m.cursor+1)
			return nil, true
		case "enter":
			if len(m.items) == 0 {
				return nil, true
			}
			it := m.items[m.cursor]
			m.over = none
			m.in.SetValue("")
			if strings.HasSuffix(it.cmd, " ") { // needs an argument
				m.in.SetValue(it.cmd)
				m.in.CursorEnd()
				return nil, true
			}
			return m.command(it.cmd), true
		}
		return nil, false
	}
	if k.String() == "enter" {
		v := strings.TrimSpace(m.in.Value())
		m.in.SetValue("")
		if strings.HasPrefix(v, ":") {
			return m.command(v), true
		}
		if m.busy {
			return nil, true
		}
		r, _ := recipe.Get(m.recipe)
		if v == "" && r.Question == "required" {
			m.errMsg = "recipe " + m.recipe + " needs a question"
			return nil, true
		}
		return m.runJob(v), true
	}
	return nil, false
}

func (m *model) toggle(o overlay) {
	if m.over == o {
		m.over = none
		m.in.SetValue("")
		return
	}
	m.over, m.cursor = o, 0
	if o == palette {
		m.in.SetValue("")
		m.filter()
	}
}

func (m *model) command(line string) tea.Cmd {
	f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), ":"))
	if len(f) == 0 {
		return nil
	}
	arg := strings.Join(f[1:], " ")
	m.errMsg = ""
	switch f[0] {
	case "q", "quit", "exit":
		return tea.Quit
	case "help", "h":
		m.toggle(help)
	case "recipe", "r":
		if _, err := recipe.MustGet(arg); err != nil {
			m.errMsg = err.Error()
			return nil
		}
		m.recipe = arg
		m.status = "recipe: " + arg
	case "target", "t", "cd":
		if arg == "" {
			arg = "."
		}
		m.input, m.tgt = arg, nil
		m.doc = "# Interlace\n\nInspecting `" + arg + "`…"
		m.render()
		return m.inspect()
	case "driver", "d":
		m.driver = arg
		m.status = "driver: " + orDefault(arg)
	case "dry":
		m.dry = !m.dry
		m.status = fmt.Sprintf("dry run: %v", m.dry)
	case "inspect", "i":
		m.doc = m.targetDoc()
		m.render()
	case "skills":
		var b strings.Builder
		b.WriteString("# Skills\n\n| name | layer | description |\n|---|---|---|\n")
		for _, s := range m.e.Skills.All() {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", s.Name, s.Layer, strings.ReplaceAll(s.Description, "|", "/"))
		}
		m.doc = b.String()
		m.render()
	case "recipes":
		var b strings.Builder
		b.WriteString("# Recipes\n\n| name | question | summary |\n|---|---|---|\n")
		for _, r := range recipe.All() {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", r.Name, orDash(r.Question), r.Summary)
		}
		m.doc = b.String()
		m.render()
	default:
		if _, ok := recipe.Get(f[0]); ok { // ":explain" = run a recipe now
			m.recipe = f[0]
			return m.runJob(arg)
		}
		m.errMsg = "unknown command :" + f[0] + " (f1 for help)"
	}
	return nil
}

func (m *model) paletteItems() []item {
	items := []item{}
	for _, r := range recipe.All() {
		if !r.Ready {
			continue
		}
		items = append(items, item{":" + r.Name, r.Summary, ":" + r.Name})
	}
	return append(items,
		item{":recipe", "set the recipe used by enter", ":recipe "},
		item{":target", "inspect another path or program", ":target "},
		item{":driver", "use another WrAPI driver (empty = default)", ":driver "},
		item{":dry", "toggle dry run (show the request)", ":dry"},
		item{":inspect", "show the target", ":inspect"},
		item{":skills", "list skills", ":skills"},
		item{":recipes", "list recipes", ":recipes"},
		item{":help", "keys and commands", ":help"},
		item{":q", "quit", ":q"},
	)
}

func (m *model) filter() {
	q := strings.ToLower(strings.TrimPrefix(m.in.Value(), ":"))
	m.items = m.items[:0]
	for _, it := range m.paletteItems() {
		if q == "" || strings.Contains(strings.ToLower(it.name+" "+it.desc), q) {
			m.items = append(m.items, it)
		}
	}
	m.cursor = min(m.cursor, max(0, len(m.items)-1))
}

func (m *model) targetDoc() string {
	if m.tgt == nil {
		return "# Interlace\n\nNo target."
	}
	t := m.tgt
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n`%s`\n\n", t.Name, t.Summary())
	if t.Path != "" {
		fmt.Fprintf(&b, "- **path** `%s`\n", t.Path)
	}
	if t.FileCount > 0 {
		fmt.Fprintf(&b, "- **files** %d\n", t.FileCount)
	}
	var docs []string
	for _, d := range t.Docs {
		docs = append(docs, "`"+d.Source+"`")
	}
	if len(docs) > 0 {
		fmt.Fprintf(&b, "- **docs** %s\n", strings.Join(docs, ", "))
	}
	if ms, err := m.e.Skills.Select(*t, nil); err == nil && len(ms) > 0 {
		var names []string
		for _, s := range ms {
			names = append(names, s.Skill.Name)
		}
		fmt.Fprintf(&b, "- **skills** %s\n", strings.Join(names, ", "))
	}
	for _, n := range t.Notes {
		fmt.Fprintf(&b, "- _%s_\n", n)
	}
	b.WriteString("\nType a question and press **enter**, or **tab** for the palette (`:explain`, `:tldr`, `:skill`, …).\n")
	return b.String()
}

func (m *model) render() {
	m.vp.SetContent(m.st.Markdown(m.doc, m.w))
}

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	// Top bar.
	left := m.st.Title.Render("INTERLACE") + " "
	tname := m.input
	if m.tgt != nil {
		tname = m.tgt.Name + " · " + m.tgt.Summary()
	}
	right := fmt.Sprintf(" %s · %s · %s · %s ", m.recipe, m.e.Provider.Name(), orDefault(m.driver), m.e.Policy)
	if m.dry {
		right = " dry ·" + right
	}
	mid := m.st.Second.Render(trunc(tname, max(0, m.w-lipgloss.Width(left)-lipgloss.Width(right)-1)))
	gap := max(0, m.w-lipgloss.Width(left)-lipgloss.Width(mid)-lipgloss.Width(right))
	top := left + mid + strings.Repeat(" ", gap) + m.st.Muted.Render(right)

	body := m.vp.View()
	switch m.over {
	case help:
		body = m.overlayBox(helpText, m.vp.Height)
	case palette:
		body = m.overlayBox(m.paletteView(), m.vp.Height)
	}

	// Status line.
	status := m.st.Muted.Render(m.status)
	if m.busy {
		status = m.spin.View() + " " + m.st.Accent.Render("asking") + " " + m.st.Muted.Render(m.status) + m.st.Muted.Render(" · esc cancels")
	}
	if m.errMsg != "" {
		status = m.st.Danger.Render("✗ " + trunc(m.errMsg, m.w-3))
	}
	return lipgloss.JoinVertical(lipgloss.Left, top, body, status, m.in.View())
}

func (m *model) overlayBox(content string, height int) string {
	box := m.st.Border.Padding(0, 1).Width(min(m.w-4, 80)).Render(content)
	return lipgloss.Place(m.w, height, lipgloss.Center, lipgloss.Center, box)
}

func (m *model) paletteView() string {
	var b strings.Builder
	b.WriteString(m.st.Head.Render("Command palette") + m.st.Muted.Render("  type to filter · ↑↓ · enter · esc") + "\n\n")
	limit := max(3, m.vp.Height-6)
	start := max(0, m.cursor-limit+1)
	for i := start; i < len(m.items) && i < start+limit; i++ {
		it := m.items[i]
		line := fmt.Sprintf("%-10s %s", it.name, m.st.Muted.Render(it.desc))
		if i == m.cursor {
			line = m.st.Hi.Render(fmt.Sprintf("%-10s", it.name)) + " " + it.desc
		}
		b.WriteString(line + "\n")
	}
	if len(m.items) == 0 {
		b.WriteString(m.st.Muted.Render("no match"))
	}
	return strings.TrimRight(b.String(), "\n")
}

const helpText = `Keys
  enter        run the current recipe (input = question)
  tab, ctrl+p  command palette
  f1, ?        this help
  pgup/pgdn    scroll the answer (also ↑↓, mouse)
  esc          close overlay / cancel the request
  ctrl+c       cancel the request, quit when idle

Commands
  :RECIPE [text]   run a recipe now (:explain, :tldr, :skill …)
  :recipe NAME     set the recipe for enter
  :target PATH     inspect another path or program
  :driver ID       WrAPI driver (empty = default)
  :dry             toggle dry run
  :inspect :skills :recipes :help :q`

func orDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func trunc(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
