package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
)

// drain runs commands synchronously, feeding their messages back, the way
// the program loop would (ticks and blinks are dropped).
func drain(t *testing.T, m *model, c tea.Cmd) {
	t.Helper()
	for i := 0; c != nil && i < 20; i++ {
		msg := c()
		switch msg := msg.(type) {
		case listMsg, docMsg, inspectMsg, resultMsg:
			_, c = m.Update(msg)
		case tea.BatchMsg:
			var next []tea.Cmd
			for _, b := range msg {
				if b == nil {
					continue
				}
				switch bm := b().(type) {
				case listMsg, docMsg, inspectMsg, resultMsg:
					_, nc := m.Update(bm)
					next = append(next, nc)
				}
			}
			c = tea.Batch(next...)
		default:
			return
		}
	}
}

func TestLibraryView(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("NO_COLOR", "1")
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

	// Next source (wiki is empty), then recipes, filtered by typing.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	drain(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	drain(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	drain(t, m, cmd)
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
	if m.view != viewSettings || !strings.Contains(m.View(), "INTERLACE_PROVIDER") {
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
