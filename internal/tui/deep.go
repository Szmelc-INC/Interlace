package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/pflag"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/pipeline"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// deepMsg is the outcome of a deep job. Unlike an answer, an unfinished one
// has a report and an error.
type deepMsg struct {
	summary, dir string
	skipped      []string
	err          error
	dur          time.Duration
	ch           chan provider.Event
}

// deepCommand runs ":deep docs [TOPIC] [NOTES]" (without TOPIC: the target)
// and ":deep locales FILE --to LANGS [NOTES]", with the flags of the CLI.
func (m *model) deepCommand(line string) tea.Cmd {
	usage := i18n.T("usage: :deep docs [TOPIC] [NOTES] [-f FORMATS] [-l LANGS] [-o DIR] · :deep locales FILE --to LANGS [-o DIR]")
	args, err := pipeline.Split(line)
	if err != nil {
		m.errMsg = err.Error()
		return nil
	}
	if len(args) == 0 {
		m.errMsg = usage
		return nil
	}
	if m.busy {
		m.errMsg = i18n.T("a job is running (esc cancels it)")
		return nil
	}
	f := pflag.NewFlagSet("deep", pflag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.Usage = func() {}
	parse := func() bool {
		if err := f.Parse(args[1:]); errors.Is(err, pflag.ErrHelp) {
			m.errMsg = usage
			return false
		} else if err != nil {
			m.errMsg = err.Error()
			return false
		}
		return true
	}
	switch args[0] {
	case "docs":
		var j pipeline.DocsJob
		j.Flags(f)
		if !parse() {
			return nil
		}
		if j.Topic = m.input; f.NArg() > 0 {
			j.Topic, j.Notes = f.Arg(0), strings.Join(f.Args()[1:], " ")
		}
		j.Driver, j.Plan = m.driver, j.Plan || m.dry
		j.Steps, j.Time = provider.Unlimited, provider.Unlimited
		return m.runDeep("deep docs · "+j.Topic, func(ctx context.Context, on provider.OnEvent) deepMsg {
			j.OnEvent = on
			r, err := pipeline.Docs(ctx, m.e, j)
			d := deepMsg{dir: r.Dir, skipped: r.Skipped, err: err}
			if len(r.Pages) > 0 {
				d.summary = r.Summary()
			}
			return d
		})
	case "locales":
		var j pipeline.LocalesJob
		j.Flags(f)
		if !parse() {
			return nil
		}
		if f.NArg() == 0 || len(j.Langs) == 0 {
			m.errMsg = usage
			return nil
		}
		j.File, j.Notes = f.Arg(0), strings.Join(f.Args()[1:], " ")
		j.Driver, j.Plan = m.driver, j.Plan || m.dry
		return m.runDeep("deep locales · "+j.File, func(ctx context.Context, on provider.OnEvent) deepMsg {
			j.OnEvent = on
			r, err := pipeline.Locales(ctx, m.e, j)
			d := deepMsg{dir: r.Dir, err: err}
			if len(r.Locales) > 0 {
				d.summary = r.Summary()
			}
			return d
		})
	}
	m.errMsg = usage
	return nil
}

func (m *model) runDeep(title string, run func(context.Context, provider.OnEvent) deepMsg) tea.Cmd {
	if m.view != viewChat {
		m.setView(viewChat)
	}
	ctx, ch, on := m.begin(title)
	cancel := m.cancel
	m.status = title
	m.doc = "# " + title
	m.render()
	return tea.Batch(m.spin.Tick, waitEvent(ch), func() tea.Msg {
		defer close(ch)
		defer cancel()
		start := time.Now()
		d := run(ctx, on)
		d.ch, d.dur = ch, time.Since(start)
		return d
	})
}

func (m *model) deepDone(d deepMsg) {
	if d.ch != m.evCh {
		return // cancelled, and another job has begun
	}
	m.busy = false
	if d.err != nil && m.ctx.Err() == nil && !errors.Is(d.err, context.Canceled) {
		m.errMsg = d.err.Error()
	}
	if d.summary == "" {
		return
	}
	var b strings.Builder
	b.WriteString(d.summary)
	for _, s := range d.skipped {
		b.WriteString("- " + i18n.T("%s exists and differs (--force replaces it)", "`"+s+"`") + "\n")
	}
	fmt.Fprintf(&b, "\n%s\n", i18n.T("workspace %s", "`"+d.dir+"`"))
	m.answer = b.String()
	m.doc = m.resultDoc()
	m.status = m.title + " · " + d.dur.Round(100*time.Millisecond).String()
	if m.view == viewChat {
		m.render()
		m.vp.GotoTop()
	}
}
