package library

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// Action is something a source can do with an item (stop a run, …).
type Action struct {
	Key   string // TUI key, e.g. ctrl+x
	Label string // English, translated when drawn
}

// Actor is a source with item actions. Do returns a short status message.
type Actor interface {
	Actions(it Item) []Action
	Do(ctx context.Context, it Item, key string) (string, error)
}

// Live is a source whose items change on their own; the TUI refreshes it
// while Live reports true.
type Live interface {
	Live(items []Item) bool
}

func init() {
	Register(12, func(e *engine.Engine) Source {
		if r, ok := e.Provider.(provider.RunManager); ok {
			return runSource{r}
		}
		return nil
	})
	Register(14, func(e *engine.Engine) Source {
		if h, ok := e.Provider.(provider.Historian); ok {
			return convSource{h}
		}
		return nil
	})
}

// WrAPI agent and chain runs.

type runSource struct{ r provider.RunManager }

func (runSource) ID() string    { return "runs" }
func (runSource) Title() string { return i18n.T("WrAPI runs") }

// Item IDs are KIND/ID; Tag is the status.
func (s runSource) List(ctx context.Context) ([]Item, error) {
	rs, err := s.r.Runs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rs))
	for _, r := range rs {
		sub := r.Kind
		if r.Dir != "" {
			sub += " · " + r.Dir
		}
		if r.Step > 0 {
			sub += fmt.Sprintf(" · %s %d", map[string]string{"agent": "step", "chain": "round"}[r.Kind], r.Step)
		}
		items = append(items, Item{ID: r.Kind + "/" + r.ID, Title: oneLine(r.Title), Subtitle: sub, Tag: r.Status, Time: r.Updated})
	}
	return items, nil
}

func (s runSource) Get(ctx context.Context, id string) (Doc, error) {
	kind, rid, _ := strings.Cut(id, "/")
	evs, err := s.r.RunLog(ctx, kind, rid, 200)
	if err != nil {
		return Doc{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", rid)
	var result string
	for _, e := range evs {
		b.WriteString(EventLine(e) + "\n")
		if e.Type == "done" {
			result = e.Text
		}
	}
	if result != "" {
		b.WriteString("\n## " + i18n.T("Result") + "\n\n" + result + "\n")
	}
	fmt.Fprintf(&b, "\n---\n`wrapi %s log -f %s`\n", kind, rid)
	return Doc{Title: rid, Markdown: b.String()}, nil
}

// EventLine renders one event as a Markdown list item.
func EventLine(e provider.Event) string {
	mark := "·"
	if !e.OK && (e.Type == "result" || e.Type == "step" || e.Type == "error") {
		mark = "✗"
	}
	var what []string
	for _, s := range []string{e.Type, e.Step, e.Tool} {
		if s != "" {
			what = append(what, s)
		}
	}
	line := "- " + mark + " **" + strings.Join(what, " ") + "**"
	if e.Arg != "" {
		line += " `" + oneLine(e.Arg) + "`"
	}
	if e.Text != "" && e.Type != "done" {
		t := oneLine(e.Text)
		if r := []rune(t); len(r) > 160 {
			t = string(r[:159]) + "…"
		}
		line += " " + t
	}
	if !e.Time.IsZero() {
		line += " _" + e.Time.Local().Format("15:04:05") + "_"
	}
	return line
}

func (s runSource) Actions(it Item) []Action {
	switch it.Tag {
	case "running", "queued":
		return []Action{{"ctrl+x", "stop"}}
	case "stopped", "failed", "lost":
		return []Action{{"ctrl+r", "resume in the background"}}
	}
	return nil
}

func (s runSource) Do(ctx context.Context, it Item, key string) (string, error) {
	kind, id, _ := strings.Cut(it.ID, "/")
	switch key {
	case "ctrl+x":
		return i18n.T("stopping %s", id), s.r.StopRun(ctx, kind, id)
	case "ctrl+r":
		return i18n.T("resumed %s in the background", id), s.r.ResumeRun(ctx, kind, id)
	}
	return "", fmt.Errorf("no action %s", key)
}

func (runSource) Live(items []Item) bool {
	for _, it := range items {
		if it.Tag == "running" || it.Tag == "queued" {
			return true
		}
	}
	return false
}

// WrAPI conversation history (every exchange WrAPI kept).

type convSource struct{ h provider.Historian }

func (convSource) ID() string    { return "wrapi-history" }
func (convSource) Title() string { return i18n.T("WrAPI history") }

func (s convSource) List(ctx context.Context) ([]Item, error) {
	cs, err := s.h.Conversations(ctx, 300)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(cs))
	for _, c := range cs {
		sub := fmt.Sprintf("%d %s · %s", c.Turns, i18n.T("turns"), strings.Join(c.Drivers, ","))
		if len(c.Runs) > 0 {
			sub += " · " + strings.Join(c.Runs, ",")
		}
		items = append(items, Item{ID: c.ID, Title: oneLine(c.Title), Subtitle: sub, Tag: c.ID, Time: c.Last})
	}
	return items, nil
}

func (s convSource) Get(ctx context.Context, id string) (Doc, error) {
	t, err := s.h.ConversationText(ctx, id)
	return Doc{Title: id, Markdown: t}, err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// RefreshEvery is how often the TUI refreshes a Live source.
const RefreshEvery = 2 * time.Second
