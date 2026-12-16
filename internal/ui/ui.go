// Package ui holds the styles shared by the CLI and the TUI, built from the
// configurable theme, plus Markdown rendering and aligned tables.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"

	"github.com/Szmelc-INC/Interlace/internal/config"
)

// Styles are the themed lipgloss styles.
type Styles struct {
	Theme   config.Theme
	Color   bool
	Title   lipgloss.Style // accent fill, white text
	Head    lipgloss.Style // section headings
	Accent  lipgloss.Style // links, names
	Muted   lipgloss.Style
	Second  lipgloss.Style
	Danger  lipgloss.Style
	Hi      lipgloss.Style // aquamarine highlight, black text (1–2 per screen)
	Border  lipgloss.Style
	Faint   lipgloss.Style
	BarBg   lipgloss.Style
	InputBg lipgloss.Style
}

// ColorEnabled reports whether color should be used for w.
func ColorEnabled(noColor bool, w *os.File) bool {
	if noColor || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return term.IsTerminal(w.Fd())
}

// New builds styles; color=false turns every style into plain text.
func New(t config.Theme, color bool) Styles {
	if color {
		lipgloss.SetColorProfile(termenv.TrueColor)
		lipgloss.SetHasDarkBackground(true)
	} else {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	c := func(s string) lipgloss.Color { return lipgloss.Color(s) }
	return Styles{
		Theme:   t,
		Color:   color,
		Title:   lipgloss.NewStyle().Background(c(t.Accent)).Foreground(c("#ffffff")).Bold(true).Padding(0, 1),
		Head:    lipgloss.NewStyle().Foreground(c(t.AccentText)).Bold(true),
		Accent:  lipgloss.NewStyle().Foreground(c(t.AccentText)),
		Muted:   lipgloss.NewStyle().Foreground(c("#6b6b6b")),
		Second:  lipgloss.NewStyle().Foreground(c(t.Secondary)),
		Danger:  lipgloss.NewStyle().Foreground(c(t.DangerText)),
		Hi:      lipgloss.NewStyle().Background(c(t.Highlight)).Foreground(c("#000000")).Bold(true).Padding(0, 1),
		Border:  lipgloss.NewStyle().BorderStyle(lipgloss.RoundedBorder()).BorderForeground(c(t.Line)),
		Faint:   lipgloss.NewStyle().Foreground(c(t.Line)),
		BarBg:   lipgloss.NewStyle().Background(c(t.Raised)).Foreground(c(t.Secondary)),
		InputBg: lipgloss.NewStyle().Background(c(t.Surface)),
	}
}

func sp(s string) *string { return &s }
func bp(b bool) *bool     { return &b }

// markdownStyle is glamour's dark style recolored with the theme. Code
// blocks drop chroma highlighting, whose palettes include purple.
func markdownStyle(t config.Theme) ansi.StyleConfig {
	s := styles.DarkStyleConfig
	s.Document.Margin = nil
	s.Heading.Color = sp(t.AccentText)
	s.H1.Color = sp("#ffffff")
	s.H1.BackgroundColor = sp(t.Accent)
	s.Link.Color = sp(t.AccentText)
	s.LinkText.Color = sp(t.AccentText)
	s.LinkText.Bold = bp(true)
	s.Code.Color = sp(t.Highlight)
	s.Code.BackgroundColor = sp(t.Raised)
	cb := s.CodeBlock
	cb.Chroma = nil
	cb.Theme = ""
	cb.Color = sp(t.Secondary)
	s.CodeBlock = cb
	s.BlockQuote.Color = sp(t.Secondary)
	s.Item.Color = nil
	return s
}

// Markdown renders md for a terminal of the given width; without color it
// returns md unchanged.
func (s Styles) Markdown(md string, width int) string {
	if !s.Color {
		return md
	}
	if width <= 0 || width > 120 {
		width = min(max(width, 40), 120)
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(markdownStyle(s.Theme)),
		glamour.WithWordWrap(width-2),
		glamour.WithColorProfile(termenv.TrueColor),
	)
	if err != nil {
		return md
	}
	out, err := r.Render(md)
	if err != nil {
		return md
	}
	return strings.Trim(out, "\n") + "\n"
}

// Width is the terminal width of f, or 100.
func Width(f *os.File) int {
	if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
		return w
	}
	return 100
}

// Table writes aligned columns; the header row is styled.
func (s Styles) Table(w io.Writer, header []string, rows [][]string) {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = lipgloss.Width(h)
	}
	for _, r := range rows {
		for i := range header {
			if i < len(r) {
				widths[i] = max(widths[i], lipgloss.Width(r[i]))
			}
		}
	}
	line := func(cells []string, style func(int, string) string) {
		var b strings.Builder
		for i := range header {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			pad := widths[i] - lipgloss.Width(cell)
			if i == len(header)-1 {
				pad = 0
			}
			b.WriteString(style(i, cell) + strings.Repeat(" ", pad))
			if i < len(header)-1 {
				b.WriteString("  ")
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
	line(header, func(_ int, c string) string { return s.Head.Render(c) })
	for _, r := range rows {
		line(r, func(i int, c string) string {
			if i == 0 {
				return s.Accent.Render(c)
			}
			return c
		})
	}
}
