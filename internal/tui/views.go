package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/library"
)

// view is a top-level screen. Each has a tab, a :view name and the
// keymap action "view.NAME".
type view int

const (
	viewChat view = iota
	viewLibrary
	viewSettings
)

type viewInfo struct {
	name  string // :view NAME
	title string // English tab label, translated when drawn
}

var views = []viewInfo{
	{"chat", "Chat"},
	{"library", "Library"},
	{"settings", "Settings"},
}

func viewByName(n string) (view, bool) {
	for i, v := range views {
		if v.name == n || strings.HasPrefix(v.name, n) && n != "" {
			return view(i), true
		}
	}
	return 0, false
}

// libState is the Library view: sources on the left, the filtered items in
// the middle, the open item on the right (or full screen when narrow).
type libState struct {
	sources []library.Source
	src     int
	all     []library.Item
	items   []library.Item
	cur     int
	filter  string
	doc     library.Doc
	docID   string
	fetch   string // lookup row the user asked to fetch (online readers wait for enter)
	full    bool   // preview fills the body
	pv      viewport.Model
	loading bool
	err     string
}

type listMsg struct {
	src   int
	items []library.Item
	err   error
}

type docMsg struct {
	id  string
	doc library.Doc
	err error
}

type actionMsg struct {
	text string
	err  error
}

type refreshMsg struct{ src int }

func (m *model) setView(v view) tea.Cmd {
	m.view, m.over, m.errMsg = v, none, ""
	m.in.SetValue("")
	m.placeholder()
	switch v {
	case viewLibrary:
		if m.lib.all == nil {
			return m.loadList()
		}
	case viewSettings:
		m.vp.SetContent(m.st.Markdown(m.settingsDoc(), m.w))
		m.vp.GotoTop()
	default:
		m.render()
	}
	return nil
}

// placeholder hints at the current view's keys, as bound.
func (m *model) placeholder() {
	switch m.view {
	case viewLibrary:
		m.in.Placeholder = i18n.T("type to filter · %s/%s select · %s/%s source · %s open · %s use in chat",
			m.bound("up"), m.bound("down"), m.bound("source.prev"), m.bound("source.next"), m.bound("submit"), m.bound("use"))
	case viewSettings:
		m.in.Placeholder = i18n.T(":set KEY VALUE · :unset KEY · :edit · %s chat", m.bound("view.chat"))
	default:
		m.in.Placeholder = i18n.T("ask anything about the target · : for commands · %s help", m.bound("help"))
	}
}

func (m *model) loadList() tea.Cmd {
	if len(m.lib.sources) == 0 {
		return nil
	}
	i, s := m.lib.src, m.lib.sources[m.lib.src]
	m.lib.loading, m.lib.err = true, ""
	return func() tea.Msg {
		items, err := s.List(m.ctx)
		return listMsg{i, items, err}
	}
}

func (m *model) loadDoc() tea.Cmd {
	if m.lib.cur >= len(m.lib.items) {
		m.lib.doc, m.lib.docID = library.Doc{}, ""
		m.renderPreview()
		return nil
	}
	s, id := m.lib.sources[m.lib.src], m.lib.items[m.lib.cur].ID
	if id == m.lib.docID {
		return nil
	}
	m.lib.docID = id
	// An online lookup waits for enter: no request per keystroke.
	if library.IsLookup(id) && library.IsRemote(s) && m.lib.fetch != id {
		m.lib.doc = library.Doc{Markdown: "_" + i18n.T("enter: look %q up online (%s)", m.lib.items[m.lib.cur].Title, s.Title()) + "_"}
		m.renderPreview()
		return nil
	}
	// Code blocks get a margin of 2 on each side in the preview.
	width := m.lib.pv.Width - 6
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(library.WithWidth(m.ctx, width))
		defer cancel()
		d, err := library.Open(ctx, s, id)
		return docMsg{id, d, err}
	}
}

func (m *model) libUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case listMsg:
		if msg.src != m.lib.src {
			return nil, true
		}
		m.lib.loading = false
		if msg.err != nil {
			m.lib.err = msg.err.Error()
		}
		keep := ""
		if m.lib.cur < len(m.lib.items) {
			keep = m.lib.items[m.lib.cur].ID
		}
		m.lib.all, m.lib.docID = msg.items, ""
		if m.lib.all == nil {
			m.lib.all = []library.Item{}
		}
		m.refilter(true)
		for i, it := range m.lib.items {
			if it.ID == keep {
				m.lib.cur = i
			}
		}
		cmds := []tea.Cmd{m.loadDoc()}
		if lv, ok := m.lib.sources[msg.src].(library.Live); ok && lv.Live(m.lib.all) {
			src := msg.src
			cmds = append(cmds, tea.Tick(library.RefreshEvery, func(time.Time) tea.Msg { return refreshMsg{src} }))
		}
		return tea.Batch(cmds...), true
	case refreshMsg:
		if msg.src != m.lib.src || m.view != viewLibrary || m.lib.loading {
			return nil, true
		}
		i, s := m.lib.src, m.lib.sources[m.lib.src]
		return func() tea.Msg {
			items, err := s.List(m.ctx)
			return listMsg{i, items, err}
		}, true
	case actionMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.status = msg.text
		}
		return m.loadList(), true
	case docMsg:
		if msg.id != m.lib.docID {
			return nil, true
		}
		if msg.err != nil {
			msg.doc = library.Doc{Markdown: "**" + i18n.T("error:") + "** " + msg.err.Error()}
		}
		m.lib.doc = msg.doc
		m.renderPreview()
		m.lib.pv.GotoTop()
		return nil, true
	}
	return nil, false
}

func (m *model) refilter(force bool) {
	q := m.in.Value()
	if strings.HasPrefix(q, ":") || (!force && q == m.lib.filter) {
		return
	}
	m.lib.filter = q
	m.lib.items = library.Filter(m.lib.all, q)
	if m.lib.src < len(m.lib.sources) {
		m.lib.items = library.WithLookup(m.lib.sources[m.lib.src], m.lib.items, q)
	}
	m.lib.cur = 0
}

// libKey handles Library keys that must not reach the text input.
func (m *model) libKey(k tea.KeyMsg) (tea.Cmd, bool) {
	move := func(d int) (tea.Cmd, bool) {
		if len(m.lib.items) == 0 {
			return nil, true
		}
		m.lib.cur = min(max(0, m.lib.cur+d), len(m.lib.items)-1)
		return m.loadDoc(), true
	}
	switch {
	case m.is("up", k):
		return move(-1)
	case m.is("down", k):
		return move(1)
	case m.is("top", k):
		return move(-len(m.lib.items))
	case m.is("bottom", k):
		return move(len(m.lib.items))
	case m.is("scroll.up", k):
		m.lib.pv.ViewUp()
		return nil, true
	case m.is("scroll.down", k):
		m.lib.pv.ViewDown()
		return nil, true
	case m.is("source.prev", k):
		return m.switchSource(-1), true
	case m.is("source.next", k):
		return m.switchSource(1), true
	case m.is("submit", k):
		if strings.HasPrefix(m.in.Value(), ":") {
			return nil, false
		}
		if m.lib.cur < len(m.lib.items) {
			if id := m.lib.items[m.lib.cur].ID; library.IsLookup(id) && library.IsRemote(m.lib.sources[m.lib.src]) && m.lib.fetch != id {
				m.lib.fetch, m.lib.docID = id, ""
				return m.loadDoc(), true
			}
		}
		if len(m.lib.items) > 0 {
			m.lib.full = !m.lib.full
			m.resizeLib()
		}
		return nil, true
	case m.is("use", k):
		return m.useInChat(), true
	}
	if act, ok := m.lib.sources[m.lib.src].(library.Actor); ok && m.lib.cur < len(m.lib.items) {
		it := m.lib.items[m.lib.cur]
		for _, a := range act.Actions(it) {
			if a.Key == k.String() {
				return func() tea.Msg {
					text, err := act.Do(m.ctx, it, a.Key)
					return actionMsg{text, err}
				}, true
			}
		}
	}
	return nil, false
}

// libHints lists the actions of the selected item for the status line.
func (m *model) libHints() string {
	if len(m.lib.sources) == 0 || m.lib.cur >= len(m.lib.items) {
		return ""
	}
	act, ok := m.lib.sources[m.lib.src].(library.Actor)
	if !ok {
		return ""
	}
	var hs []string
	for _, a := range act.Actions(m.lib.items[m.lib.cur]) {
		hs = append(hs, a.Key+" "+i18n.T(a.Label))
	}
	return strings.Join(hs, " · ")
}

// libEsc closes the full preview, then clears the filter.
func (m *model) libEsc() bool {
	switch {
	case m.lib.full:
		m.lib.full = false
		m.resizeLib()
	case m.in.Value() != "":
		m.in.SetValue("")
		m.refilter(false)
	default:
		return false
	}
	return true
}

func (m *model) switchSource(d int) tea.Cmd {
	n := len(m.lib.sources)
	if n == 0 {
		return nil
	}
	m.lib.src = (m.lib.src + d + n) % n
	m.lib.all, m.lib.items, m.lib.cur, m.lib.full = nil, nil, 0, false
	m.in.SetValue("")
	m.lib.filter = ""
	m.resizeLib()
	return m.loadList()
}

// useInChat shows the open item in Chat; an item with an input becomes the
// target, and one with a question and recipe is ready to ask again.
func (m *model) useInChat() tea.Cmd {
	if m.lib.cur >= len(m.lib.items) {
		return nil
	}
	it := m.lib.items[m.lib.cur]
	var cmd tea.Cmd
	if it.Input != "" && it.Input != m.input {
		m.input, m.tgt = it.Input, nil
		cmd = m.inspect()
	}
	if it.Recipe != "" {
		m.recipe = it.Recipe
	}
	m.setView(viewChat)
	m.doc = m.lib.doc.Markdown
	m.render()
	m.vp.GotoTop()
	if it.Question != "" {
		m.in.SetValue(it.Question)
		m.in.CursorEnd()
	}
	m.status = i18n.T("from %s: edit and press enter to ask again", m.lib.sources[m.lib.src].Title())
	return cmd
}

func (m *model) libWidths() (side, list, prev int) {
	if m.lib.full {
		return 0, 0, m.w
	}
	l := m.e.Config.Layout
	if m.w < l.WideMin {
		return 0, m.w, 0
	}
	side = l.LibrarySide
	list = max(30, (m.w-side)*l.LibraryListPct/100)
	return side, list, m.w - side - list
}

func (m *model) resizeLib() {
	_, _, pw := m.libWidths()
	if m.lib.full && m.w < m.e.Config.Layout.WideMin {
		pw = m.w
	}
	m.lib.pv.Width, m.lib.pv.Height = max(10, pw-2), max(3, m.vp.Height)
	m.renderPreview()
}

func (m *model) renderPreview() {
	md := m.lib.doc.Markdown
	if md == "" {
		md = "_" + i18n.T("nothing selected") + "_"
	}
	if m.lib.doc.Path != "" {
		md += "\n\n---\n`" + m.lib.doc.Path + "`"
	}
	m.lib.pv.SetContent(m.st.Markdown(md, m.lib.pv.Width))
}

func (m *model) libView(h int) string {
	side, lw, pw := m.libWidths()
	if m.lib.full {
		return m.lib.pv.View()
	}
	var cols []string
	if side > 0 {
		var b strings.Builder
		b.WriteString(m.st.Head.Render(i18n.T("Sources")) + "\n")
		for i, s := range m.lib.sources {
			label := trunc(s.Title(), side-2)
			if i == m.lib.src {
				b.WriteString(m.st.Accent.Render("▌"+label) + "\n")
			} else {
				b.WriteString(m.st.Muted.Render(" "+label) + "\n")
			}
		}
		cols = append(cols, lipgloss.NewStyle().Width(side).Height(h).Render(b.String()))
	}
	cols = append(cols, lipgloss.NewStyle().Width(lw).Height(h).Render(m.listView(lw, h)))
	if pw > 0 {
		cols = append(cols, lipgloss.NewStyle().Width(pw).Height(h).BorderStyle(lipgloss.NormalBorder()).
			BorderLeft(true).BorderForeground(lipgloss.Color(m.e.Config.Theme.Line)).Render(m.lib.pv.View()))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, cols...)
}

func (m *model) listView(w, h int) string {
	var b strings.Builder
	src := ""
	if len(m.lib.sources) > 0 {
		src = m.lib.sources[m.lib.src].Title()
	}
	head := fmt.Sprintf("%s  %d/%d", src, len(m.lib.items), len(m.lib.all))
	if m.lib.filter != "" {
		head += " · /" + m.lib.filter
	}
	b.WriteString(m.st.Head.Render(trunc(head, w)) + "\n")
	switch {
	case m.lib.loading:
		b.WriteString(m.st.Muted.Render(i18n.T("loading…")))
		return b.String()
	case m.lib.err != "":
		b.WriteString(m.st.Danger.Render(trunc(m.lib.err, w)))
		return b.String()
	case len(m.lib.items) == 0:
		b.WriteString(m.st.Muted.Render(i18n.T("nothing here yet")))
		return b.String()
	}
	rows := max(1, (h-1)/2)
	start := max(0, m.lib.cur-rows+1)
	for i := start; i < len(m.lib.items) && i < start+rows; i++ {
		it := m.lib.items[i]
		tag := ""
		if it.Tag != "" {
			tag = " " + it.Tag
		}
		title := trunc(it.Title, max(4, w-lipgloss.Width(tag)-3))
		sub := it.Subtitle
		if !it.Time.IsZero() {
			sub = it.Time.Local().Format("01-02 15:04") + "  " + sub
		}
		if i == m.lib.cur {
			b.WriteString(m.st.Hi.Render(" "+title+" ") + m.st.Accent.Render(tag) + "\n")
		} else {
			b.WriteString(" " + title + m.st.Muted.Render(tag) + "\n")
		}
		b.WriteString("  " + m.st.Muted.Render(trunc(sub, w-3)) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// settingsDoc shows the keymap, the effective configuration, the
// environment variables and the language. :set, :unset and :edit change
// the user file.
func (m *model) settingsDoc() string {
	var b strings.Builder
	b.WriteString("# " + i18n.T("Settings") + "\n\n")
	c := m.e.Config.Redacted()
	src := c.Sources
	if len(src) == 0 {
		src = []string{i18n.T("defaults (no config file; create %s)", config.UserFile())}
	}
	fmt.Fprintf(&b, "_%s_ %s\n\n", i18n.T("from:"), strings.Join(src, ", "))
	b.WriteString(i18n.T("Change with `:set KEY VALUE` (e.g. `:set theme.preset mono`, `:set keys.palette ctrl+space`), `:unset KEY` or `:edit`. Keys, theme and layout apply at once; the rest on the next start.") + "\n\n")
	b.WriteString("## " + i18n.T("Keys") + "\n\n| action | keys | |\n|---|---|---|\n")
	for _, a := range config.Actions {
		fmt.Fprintf(&b, "| `keys.%s` | %s | %s |\n", a.Name, strings.ReplaceAll(orDash(strings.Join(c.Keys[a.Name], " ")), "|", "\\|"), i18n.T(a.Desc))
	}
	b.WriteString("\n## " + i18n.T("Configuration") + "\n\n")
	data, _ := json.MarshalIndent(c, "", "  ")
	b.WriteString("```json\n" + string(data) + "\n```\n\n")
	b.WriteString("## " + i18n.T("Environment variables") + "\n\n| name | key | value |\n|---|---|---|\n")
	for _, e := range config.EnvVars {
		v, ok := os.LookupEnv(e.Name)
		switch {
		case !ok:
			v = "-"
		case strings.Contains(e.Name, "TOKEN"):
			v = "********"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", e.Name, orDash(e.Key), strings.ReplaceAll(trunc(v, 40), "|", "/"))
	}
	b.WriteString("\n## " + i18n.T("Language") + "\n\n")
	fmt.Fprintf(&b, "%s **%s** · `interlace locales`\n", i18n.T("current:"), i18n.Lang())
	return b.String()
}

func (m *model) tabs() string {
	var parts []string
	for i, v := range views {
		label := i18n.T(v.title)
		if view(i) == m.view {
			parts = append(parts, m.st.Title.Render(label))
		} else {
			parts = append(parts, m.st.Muted.Render(" "+label+" "))
		}
	}
	return strings.Join(parts, "")
}
