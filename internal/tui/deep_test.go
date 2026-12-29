package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

type translator struct{ answer string }

func (translator) Name() string                                       { return "fake" }
func (translator) Drivers(context.Context) ([]provider.Driver, error) { return nil, nil }
func (p translator) Ask(context.Context, provider.Request) (provider.Answer, error) {
	return provider.Answer{Text: p.answer}, nil
}

func TestDeepCommand(t *testing.T) {
	isolate(t)
	t.Setenv("INTERLACE_OFFLINE", "1")
	c := config.Default()
	c.Provider = "dry"
	dir := filepath.Join(t.TempDir(), "my demo")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644)
	src := filepath.Join(dir, "en.yml")
	_ = os.WriteFile(src, []byte("hi: Hello\nbye: Bye %s\n"), 0o644)
	e, err := engine.New(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), e, dir)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	// An unfinished job shows its report and the error.
	e.Provider = translator{`{"1":"Cześć","2":"Pa"}`}
	line := `:deep locales "` + src + `" --to pl -o "` + dir + `"`
	drain(t, m, m.command(line))
	if m.busy || !strings.Contains(m.doc, "1/2") || !strings.Contains(m.doc, "workspace") || !strings.Contains(m.errMsg, "incomplete") {
		t.Fatalf("busy=%v err=%q doc:\n%s", m.busy, m.errMsg, m.doc)
	}
	e.Provider = translator{`{"1":"Pa %s"}`}
	drain(t, m, m.command(line))
	b, _ := os.ReadFile(filepath.Join(dir, "pl.yml"))
	if m.errMsg != "" || string(b) != "hi: Cześć\nbye: Pa %s\n" {
		t.Fatalf("err=%q file:\n%s", m.errMsg, b)
	}

	// The target is the default topic; dry only plans.
	m.command(":dry")
	drain(t, m, m.command(":deep docs -f man --section 7"))
	if m.errMsg != "" || !strings.Contains(m.doc, "my-demo.7") {
		t.Fatalf("err=%q doc:\n%s", m.errMsg, m.doc)
	}

	for _, bad := range []string{":deep", ":deep x", ":deep locales a.json", ":deep docs --nope", `:deep docs "x`} {
		if cmd := m.command(bad); cmd != nil || m.errMsg == "" {
			t.Errorf("%s accepted", bad)
		}
	}

	// One job at a time; a late result of a cancelled one is dropped.
	m.command(":deep docs -n")
	old := m.evCh
	if m.command(":deep docs -n") != nil || m.errMsg == "" || m.command(":explain") != nil || m.evCh != old {
		t.Error("second job started")
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	m.command(":deep docs -n")
	m.Update(deepMsg{ch: old, summary: "stale"})
	if !m.busy || strings.Contains(m.doc, "stale") {
		t.Error("stale result shown")
	}
}
