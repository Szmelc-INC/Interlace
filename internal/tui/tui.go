// Package tui is the terminal UI front end. Like the CLI it only talks to
// engine.Engine.
//
// Views: Chat (ask about the target), Library (browse history, wiki pages,
// skills, recipes and every other library.Source), Settings. f2–f4 or
// alt+1–3 switch views. In Chat, enter runs the current recipe with the
// input as question; in Library, typing filters and enter opens. ":" starts
// a command everywhere (see helpText); ctrl+p or tab opens the palette; f1
// or "?" (on an empty input) toggles help; esc closes; ctrl+c quits.
package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/integration"
	"github.com/Szmelc-INC/Interlace/internal/library"
	"github.com/Szmelc-INC/Interlace/internal/policy"
	"github.com/Szmelc-INC/Interlace/internal/provider"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/target"
	"github.com/Szmelc-INC/Interlace/internal/ui"
)

// ConfigFile is the user config file :set, :unset and :edit change
// ("" = config.UserFile()); the CLI sets it from --config.
var ConfigFile string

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

	view view
	lib  libState

	runner   string            // "" = the recipe's own
	steer    provider.Steering // WrAPI prompts for agents and chains
	progress []string          // agent/chain events of the latest job
	evCh     chan provider.Event
	answer   string
	title    string // the running job, over its progress
}

// eventMsg carries one agent or chain event; ch delivers the next one.
type eventMsg struct {
	e  provider.Event
	ch chan provider.Event
}

func waitEvent(ch chan provider.Event) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-ch
		if !ok {
			return nil
		}
		return eventMsg{e, ch}
	}
}

// integrationsMsg carries the rendered status page of the Szmelc tools.
type integrationsMsg struct{ doc string }

type inspectMsg struct {
	t   target.Target
	err error
}

type resultMsg struct {
	res engine.Result
	err error
	dur time.Duration
	ch  chan provider.Event
}

func newModel(ctx context.Context, e *engine.Engine, input string) *model {
	st := ui.New(e.Config.Theme, ui.ColorEnabled(false, os.Stdout))
	in := textinput.New()
	in.Prompt = "› "
	in.PromptStyle = st.Accent
	in.Focus()
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = st.Accent
	m := &model{ctx: ctx, e: e, st: st, input: input, recipe: "ask", driver: e.Config.Driver,
		in: in, spin: sp, vp: viewport.New(80, 20)}
	m.lib.sources = library.Sources(e)
	m.lib.pv = viewport.New(40, 20)
	m.in = in
	m.placeholder()
	m.doc = "# Interlace\n\n" + i18n.T("Inspecting `%s`…", input)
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

// begin prepares the model for a job that sends events to on until it
// closes the channel.
func (m *model) begin(title string) (context.Context, chan provider.Event, provider.OnEvent) {
	ch := make(chan provider.Event, 256)
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel, m.busy, m.errMsg, m.progress, m.evCh, m.title = cancel, true, "", nil, ch, title
	return ctx, ch, func(e provider.Event) {
		select {
		case ch <- e:
		default: // never block the run on a slow screen
		}
	}
}

func (m *model) runJob(question string) tea.Cmd {
	if m.busy {
		m.errMsg = i18n.T("a job is running (esc cancels it)")
		return nil
	}
	ctx, ch, on := m.begin(m.recipe + " · " + m.runLabel())
	j := engine.Job{Recipe: m.recipe, Input: m.input, Question: question, Runner: m.runner, Steering: m.steer, OnEvent: on}
	cancel := m.cancel
	m.status = fmt.Sprintf("%s · %s", m.recipe, m.e.Provider.Name())
	dry, driver := m.dry, m.driver
	return tea.Batch(m.spin.Tick, waitEvent(ch), func() tea.Msg {
		defer close(ch)
		defer cancel()
		start := time.Now()
		pl, err := m.e.Plan(ctx, j)
		if err != nil {
			return resultMsg{err: err, ch: ch}
		}
		if dry {
			md := fmt.Sprintf("# Role\n\n%s\n\n# Context\n\n%s\n\n# Task\n\n%s", pl.Prompt.Role, pl.Prompt.Context, pl.Prompt.Task)
			return resultMsg{res: engine.Result{Plan: pl, Answer: provider.Answer{Text: md, Driver: "dry"}}, dur: time.Since(start), ch: ch}
		}
		pl.Job.Driver = driver
		res, err := m.e.Execute(ctx, pl)
		return resultMsg{res: res, err: err, dur: time.Since(start), ch: ch}
	})
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	if c, ok := m.libUpdate(msg); ok {
		return m, c
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.in.Width = max(10, m.w-6)
		m.vp.Width, m.vp.Height = m.w, max(3, m.h-4)
		m.resizeLib()
		if m.view == viewSettings {
			m.vp.SetContent(m.st.Markdown(m.settingsDoc(), m.w))
		} else {
			m.render()
		}
	case editedMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else if err := config.Check(configFile()); err != nil {
			m.errMsg = err.Error()
		} else {
			m.reloadUI()
			m.status = i18n.T("saved %s", configFile())
		}
	case integrationsMsg:
		m.doc = msg.doc
		m.status = ""
		m.render()
	case inspectMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.doc = "# Interlace\n\n" + i18n.T("Could not inspect `%s`. Use `:target PATH`.", m.input)
		} else {
			m.tgt = &msg.t
			m.doc = m.targetDoc()
		}
		m.render()
	case deepMsg:
		m.deepDone(msg)
	case resultMsg:
		if msg.ch != m.evCh {
			return m, nil // cancelled, and another job has begun
		}
		m.busy = false
		if msg.err != nil {
			if m.ctx.Err() == nil && msg.err != context.Canceled {
				m.errMsg = msg.err.Error()
			}
		} else {
			// Late events keep arriving through waitEvent, in order, and
			// are appended under the answer.
			m.answer = msg.res.Answer.Text
			m.doc = m.resultDoc()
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
	case eventMsg:
		if msg.ch != m.evCh {
			return m, nil
		}
		m.progress = append(m.progress, library.EventLine(msg.e))
		if m.busy {
			m.doc = "# " + m.title + "\n\n" + strings.Join(m.progress, "\n")
		} else {
			m.doc = m.resultDoc()
		}
		if m.view == viewChat {
			m.render()
			if m.busy {
				m.vp.GotoBottom()
			}
		}
		return m, waitEvent(msg.ch)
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
	if m.view == viewLibrary && m.over == none {
		if _, ok := msg.(tea.KeyMsg); ok {
			m.refilter(false)
			cmds = append(cmds, m.loadDoc())
		}
	}
	pane := &m.vp
	if m.view == viewLibrary {
		pane = &m.lib.pv
	}
	if _, ok := msg.(tea.MouseMsg); ok {
		*pane, c = pane.Update(msg)
		cmds = append(cmds, c)
	}
	return m, tea.Batch(cmds...)
}

// key handles keys that must not reach the text input. done=true stops
// further processing. Bindings come from the keymap (config "keys");
// ctrl+c always quits too.
func (m *model) key(k tea.KeyMsg) (tea.Cmd, bool) {
	switch {
	case k.String() == "ctrl+c" || m.is("quit", k):
		if m.busy && m.cancel != nil {
			m.cancel()
			m.busy, m.status = false, "cancelled"
			return nil, true
		}
		return tea.Quit, true
	case m.is("cancel", k):
		if m.over != none {
			m.over = none
			m.in.SetValue("")
			return nil, true
		}
		if m.view == viewLibrary && m.libEsc() {
			return nil, true
		}
		if m.busy && m.cancel != nil {
			m.cancel()
			m.busy, m.status = false, "cancelled"
		}
		m.errMsg = ""
		return nil, true
	case m.is("help", k):
		m.toggle(help)
		return nil, true
	case m.is("palette", k):
		m.toggle(palette)
		return nil, true
	}
	for i, v := range views {
		if m.is("view."+v.name, k) {
			return m.setView(view(i)), true
		}
	}
	if m.over == none && m.view == viewLibrary {
		if c, done := m.libKey(k); done {
			return c, true
		}
	}
	if m.over == palette {
		switch {
		case m.is("up", k):
			m.cursor = max(0, m.cursor-1)
			return nil, true
		case m.is("down", k):
			m.cursor = min(len(m.items)-1, m.cursor+1)
			return nil, true
		case m.is("submit", k):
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
	if m.is("submit", k) {
		v := strings.TrimSpace(m.in.Value())
		m.in.SetValue("")
		if strings.HasPrefix(v, ":") {
			return m.command(v), true
		}
		if m.busy || m.view != viewChat {
			return nil, true
		}
		r, _ := recipe.Get(m.recipe)
		if v == "" && r.Question == "required" {
			m.errMsg = "recipe " + m.recipe + " needs a question"
			return nil, true
		}
		return m.runJob(v), true
	}
	// Scrolling keys still reach the input line (ctrl+k, ctrl+u edit it).
	if m.over == none && m.view != viewLibrary {
		switch {
		case m.is("up", k):
			m.vp.LineUp(1)
		case m.is("down", k):
			m.vp.LineDown(1)
		case m.is("scroll.up", k):
			m.vp.ViewUp()
		case m.is("scroll.down", k):
			m.vp.ViewDown()
		}
	}
	return nil, false
}

// is reports whether k is bound to action. Keys that type or move the
// cursor (one character, left, right) count only on an empty input line.
func (m *model) is(action string, k tea.KeyMsg) bool {
	s := k.String()
	if !slices.Contains(m.e.Config.Keys[action], s) {
		return false
	}
	return !(utf8.RuneCountInString(s) == 1 || s == "left" || s == "right") || m.in.Value() == ""
}

// bound is the first key of action for hints, "-" when unbound.
func (m *model) bound(action string) string {
	if ks := m.e.Config.Keys[action]; len(ks) > 0 {
		return ks[0]
	}
	return "-"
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
	case "view", "v":
		v, ok := viewByName(arg)
		if !ok {
			m.errMsg = i18n.T("unknown view %q (chat, library, settings)", arg)
			return nil
		}
		return m.setView(v)
	case "chat", "library", "lib", "settings":
		v, _ := viewByName(f[0])
		return m.setView(v)
	case "history", "wiki", "pages", "runs", "man", "tldr":
		id := map[string]string{"history": "history", "wiki": "wiki", "pages": "wiki", "runs": "runs", "man": "man", "tldr": "tldr"}[f[0]]
		for i, s := range m.lib.sources {
			if s.ID() == id && (m.lib.src != i || m.lib.all == nil) {
				m.lib.src, m.lib.all = i, nil
			}
		}
		m.lib.full = false
		return m.setView(viewLibrary)
	case "recipe", "r":
		if _, err := recipe.MustGet(arg); err != nil {
			m.errMsg = err.Error()
			return nil
		}
		m.recipe = arg
		m.status = "recipe: " + arg
		if m.view != viewChat {
			m.setView(viewChat)
		}
	case "target", "t", "cd":
		if arg == "" {
			arg = "."
		}
		m.input, m.tgt = arg, nil
		m.doc = "# Interlace\n\n" + i18n.T("Inspecting `%s`…", arg)
		m.render()
		return m.inspect()
	case "driver", "d":
		m.driver = arg
		m.status = "driver: " + orDefault(arg)
	case "dry":
		m.dry = !m.dry
		m.status = fmt.Sprintf("dry run: %v", m.dry)
	case "runner":
		if arg != "" && arg != recipe.RunAsk && arg != recipe.RunAgent && !strings.HasPrefix(arg, recipe.RunChain) {
			m.errMsg = i18n.T("runner: ask, agent or chain:NAME")
			return nil
		}
		m.runner = arg
		m.status = "runner: " + m.runLabel()
	case "role", "context", "system":
		*map[string]*string{"role": &m.steer.Role, "context": &m.steer.Context, "system": &m.steer.System}[f[0]] = arg
		m.status = f[0] + ": " + orDefault(arg)
	case "set", "unset", "edit":
		return m.configCommand(f[0], f[1:])
	case "policy":
		lvl, err := policy.Parse(arg)
		if err != nil || arg == "" {
			m.errMsg = i18n.T("policy: %s", strings.Join(policy.Names(), ", "))
			return nil
		}
		m.e.Policy = lvl
		m.status = i18n.T("policy %s for this session", lvl)
	case "deep":
		_, rest, _ := strings.Cut(strings.TrimSpace(line), "deep")
		return m.deepCommand(rest)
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
	case "integrations", "integ":
		if m.view != viewChat {
			m.setView(viewChat)
		}
		m.status = i18n.T("probing integrations…")
		ctx, ids := m.ctx, f[1:]
		return func() tea.Msg {
			sts, err := integration.All(ctx, ids...)
			if err != nil {
				return integrationsMsg{"# Integrations\n\n**" + i18n.T("error:") + "** " + err.Error()}
			}
			return integrationsMsg{integration.Markdown(sts)}
		}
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
			if m.view != viewChat {
				m.setView(viewChat)
			}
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
		items = append(items, item{":" + r.Name, i18n.T(r.Summary), ":" + r.Name})
	}
	return append(items,
		item{":library", i18n.T("browse history, wiki pages, skills, recipes (f3)"), ":library"},
		item{":history", i18n.T("past questions and answers"), ":history"},
		item{":wiki", i18n.T("stored wiki pages"), ":wiki"},
		item{":chat", i18n.T("back to the chat (f2)"), ":chat"},
		item{":settings", i18n.T("configuration, environment, language (f4)"), ":settings"},
		item{":recipe", i18n.T("set the recipe used by enter"), ":recipe "},
		item{":target", i18n.T("inspect another path or program"), ":target "},
		item{":driver", i18n.T("use another WrAPI driver (empty = default)"), ":driver "},
		item{":runner", i18n.T("ask, agent or chain:NAME for enter"), ":runner "},
		item{":agent", i18n.T("let an agent work on the target now"), ":agent "},
		item{":deep docs", i18n.T("Read everything about a topic, then write man, tldr, cheat sheet, wtf and wiki pages"), ":deep docs "},
		item{":deep locales", i18n.T("Translate a whole message catalog (JSON, YAML, gettext, Fluent) into other languages"), ":deep locales "},
		item{":role", i18n.T("WrAPI role prompt for agents and chains"), ":role "},
		item{":policy", i18n.T("read, write, exec or full for this session"), ":policy "},
		item{":runs", i18n.T("WrAPI agent and chain runs"), ":runs"},
		item{":dry", i18n.T("toggle dry run (show the request)"), ":dry"},
		item{":inspect", i18n.T("show the target"), ":inspect"},
		item{":skills", i18n.T("list skills"), ":skills"},
		item{":recipes", i18n.T("list recipes"), ":recipes"},
		item{":integrations", i18n.T("status of wrapi, szmelc-router, agentic, szmelc, szmelc-code"), ":integrations"},
		item{":help", i18n.T("keys and commands"), ":help"},
		item{":q", i18n.T("quit"), ":q"},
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
		return "# Interlace\n\n" + i18n.T("No target.")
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
	b.WriteString("\n" + i18n.T("Type a question and press **enter**, or **tab** for the palette (`:explain`, `:tldr`, `:skill`, …).") + "\n")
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
	left := m.tabs() + " "
	tname := m.input
	if m.tgt != nil {
		tname = m.tgt.Name + " · " + m.tgt.Summary()
	}
	right := fmt.Sprintf(" %s · %s · %s · ", m.recipe, m.e.Provider.Name(), orDefault(m.driver))
	if r := m.runLabel(); r != recipe.RunAsk && r != m.recipe {
		right = " " + r + " ·" + right
	}
	if m.dry {
		right = " dry ·" + right
	}
	pol := m.st.Muted.Render(m.e.Policy.String() + " ")
	if m.e.Policy >= policy.Write {
		pol = m.st.Danger.Render(m.e.Policy.String() + " ")
	}
	mid := m.st.Second.Render(trunc(tname, max(0, m.w-lipgloss.Width(left)-lipgloss.Width(right)-1)))
	gap := max(0, m.w-lipgloss.Width(left)-lipgloss.Width(mid)-lipgloss.Width(right)-lipgloss.Width(pol))
	top := left + mid + strings.Repeat(" ", gap) + m.st.Muted.Render(right) + pol

	body := m.vp.View()
	if m.view == viewLibrary {
		body = m.libView(m.vp.Height)
	}
	switch m.over {
	case help:
		body = m.overlayBox(m.helpText(), m.vp.Height)
	case palette:
		body = m.overlayBox(m.paletteView(), m.vp.Height)
	}

	// Status line.
	status := m.st.Muted.Render(m.status)
	if m.view == viewLibrary && m.over == none {
		if h := m.libHints(); h != "" {
			status = m.st.Accent.Render(h) + "  " + status
		}
	}
	if m.busy {
		status = m.spin.View() + " " + m.st.Accent.Render(i18n.T("asking")) + " " + m.st.Muted.Render(m.status) + m.st.Muted.Render(" · "+i18n.T("esc cancels"))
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
	b.WriteString(m.st.Head.Render(i18n.T("Command palette")) + m.st.Muted.Render("  "+i18n.T("type to filter · ↑↓ · enter · esc")) + "\n\n")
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
		b.WriteString(m.st.Muted.Render(i18n.T("no match")))
	}
	return strings.TrimRight(b.String(), "\n")
}

// helpText is built from the keymap, so rebinding shows up here.
func (m *model) helpText() string {
	var b strings.Builder
	b.WriteString(m.st.Head.Render(i18n.T("Keys")) + m.st.Muted.Render("  "+i18n.T("rebind with :set keys.ACTION KEY,KEY")) + "\n")
	for _, a := range config.Actions {
		keys := strings.Join(m.e.Config.Keys[a.Name], " ")
		if keys == "" {
			keys = "-"
		}
		fmt.Fprintf(&b, "  %-18s %s\n", trunc(keys, 18), i18n.T(a.Desc))
	}
	b.WriteString("\n" + m.st.Head.Render(i18n.T("Commands")) + "\n")
	for _, c := range commandHelp {
		fmt.Fprintf(&b, "  %-18s %s\n", c[0], i18n.T(c[1]))
	}
	return strings.TrimRight(b.String(), "\n")
}

// commandHelp is the ":" command list for the help overlay.
var commandHelp = [][2]string{
	{":RECIPE [text]", "run a recipe now (:explain, :tldr, :skill …)"},
	{":recipe NAME", "set the recipe for enter"},
	{":target PATH", "inspect another path or program"},
	{":driver ID", "WrAPI driver (empty = default)"},
	{":dry", "toggle dry run"},
	{":runner R", "ask, agent or chain:NAME (empty = the recipe's own)"},
	{":role :context …", "WrAPI prompts for agents and chains (:system too)"},
	{":policy LEVEL", "read, write, exec, full for this session"},
	{":agent TASK", "an agent works on the target (events stream here)"},
	{":deep docs [T]", "write every kind of documentation (-f FORMATS -l LANGS -o DIR)"},
	{":deep locales F", "translate a message catalog (--to LANGS -o DIR)"},
	{":view NAME", "chat, library, settings (:history :runs :wiki :man :tldr)"},
	{":set KEY VALUE", "change the user config (:unset KEY, :edit)"},
	{":inspect :skills …", "also :recipes :integrations :help :q"},
}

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

// runLabel is the runner enter uses: the override or the recipe's own.
func (m *model) runLabel() string {
	if m.runner != "" {
		return m.runner
	}
	if r, ok := recipe.Get(m.recipe); ok && r.Runner != "" {
		return r.Runner
	}
	return recipe.RunAsk
}

// resultDoc is the answer, then the agent or chain steps that led to it.
func (m *model) resultDoc() string {
	if len(m.progress) == 0 {
		return m.answer
	}
	return m.answer + "\n\n---\n\n### " + i18n.T("Steps") + "\n\n" + strings.Join(m.progress, "\n")
}

// editedMsg arrives when the editor started by :edit exits.
type editedMsg struct{ err error }

func configFile() string {
	if ConfigFile != "" {
		return ConfigFile
	}
	return config.UserFile()
}

// configCommand runs :set KEY VALUE, :unset KEY and :edit on the user
// config file, then applies what the TUI can change live.
func (m *model) configCommand(name string, args []string) tea.Cmd {
	f := configFile()
	var err error
	switch {
	case name == "edit":
		if _, serr := os.Stat(f); os.IsNotExist(serr) {
			if err = config.Init(f, false, false); err != nil {
				break
			}
		}
		return tea.ExecProcess(config.EditorCommand(f), func(err error) tea.Msg { return editedMsg{err} })
	case name == "set" && len(args) >= 2:
		err = config.Set(f, args[0], strings.Join(args[1:], " "), false)
	case name == "unset" && len(args) == 1:
		err = config.Unset(f, args[0])
	default:
		err = fmt.Errorf("usage: :set KEY VALUE · :unset KEY · :edit")
	}
	if err != nil {
		m.errMsg = err.Error()
		return nil
	}
	m.reloadUI()
	m.status = i18n.T("saved %s", f)
	return nil
}

// reloadUI rereads the config and applies keys, theme and layout. Other
// keys keep the values (and command-line flags) this session started with.
func (m *model) reloadUI() {
	cwd, _ := os.Getwd()
	c, err := config.Load(ConfigFile, cwd)
	if err != nil {
		m.errMsg = err.Error()
		return
	}
	m.e.Config.Keys, m.e.Config.Theme, m.e.Config.Layout = c.Keys, c.Theme, c.Layout
	m.st = ui.New(c.Theme, ui.ColorEnabled(false, os.Stdout))
	m.in.PromptStyle, m.spin.Style = m.st.Accent, m.st.Accent
	m.placeholder()
	m.resizeLib()
	if m.view == viewSettings {
		m.vp.SetContent(m.st.Markdown(m.settingsDoc(), m.w))
	} else {
		m.render()
	}
}
