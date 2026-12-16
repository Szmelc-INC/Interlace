// Package library is what the TUI browses: every database Interlace keeps
// or can reach (history, wiki pages, skills, recipes, and later man pages,
// tldr pages, WrAPI chains, prompts and runs) behind one small contract.
//
// A Source lists Items and renders one as a Doc (Markdown). New sources
// plug in with Register and appear in the TUI without touching it.
package library

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/wiki"
)

// Item is one entry in a source list.
type Item struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	Tag      string    `json:"tag,omitempty"` // short label (recipe, layer, status)
	Time     time.Time `json:"time,omitempty"`
	// Input and Question, when set, let the TUI rerun or continue the item.
	Input    string `json:"input,omitempty"`
	Question string `json:"question,omitempty"`
	Recipe   string `json:"recipe,omitempty"`
}

// Doc is an item opened for reading.
type Doc struct {
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
	Path     string `json:"path,omitempty"` // file on disk, when there is one
}

// Source is one browsable database.
type Source interface {
	ID() string    // stable key (history, wiki, …)
	Title() string // translated label
	List(ctx context.Context) ([]Item, error)
	Get(ctx context.Context, id string) (Doc, error)
}

// Factory builds a source for an engine.
type Factory func(e *engine.Engine) Source

type entry struct {
	order int
	f     Factory
}

var factories []entry

// Register adds a source; order sorts the sidebar (lower first).
func Register(order int, f Factory) {
	factories = append(factories, entry{order, f})
	sort.SliceStable(factories, func(i, j int) bool { return factories[i].order < factories[j].order })
}

// Sources returns every registered source for e.
func Sources(e *engine.Engine) []Source {
	out := make([]Source, 0, len(factories))
	for _, en := range factories {
		if s := en.f(e); s != nil {
			out = append(out, s)
		}
	}
	return out
}

func init() {
	Register(10, func(e *engine.Engine) Source {
		st := e.History
		if st == nil {
			st = history.Open(config.HistoryFile())
		}
		return historySource{st}
	})
	Register(20, func(e *engine.Engine) Source {
		if e.Wiki == nil {
			return nil
		}
		return wikiSource{e.Wiki}
	})
	Register(30, func(e *engine.Engine) Source { return skillSource{e} })
	Register(40, func(*engine.Engine) Source { return recipeSource{} })
}

// History.

type historySource struct{ st *history.Store }

func (historySource) ID() string    { return "history" }
func (historySource) Title() string { return i18n.T("History") }

func (s historySource) List(context.Context) ([]Item, error) {
	rs, err := s.st.List(history.Filter{Limit: 500})
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rs))
	for _, r := range rs {
		tag := r.Recipe
		if !r.OK() {
			tag = "✗ " + tag
		}
		out = append(out, Item{ID: r.ID, Title: r.Title(), Subtitle: r.Target, Tag: tag, Time: r.Time,
			Input: r.Input, Question: r.Question, Recipe: r.Recipe})
	}
	return out, nil
}

func (s historySource) Get(_ context.Context, id string) (Doc, error) {
	r, err := s.st.Get(id)
	if err != nil {
		return Doc{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", r.Recipe+" · "+r.Target)
	meta := []string{r.Time.Local().Format(time.DateTime), r.Provider}
	if r.Driver != "" {
		meta = append(meta, r.Driver)
	}
	if r.Runner != "" && r.Runner != recipe.RunAsk {
		meta = append(meta, r.Runner)
	}
	if r.Elapsed > 0 {
		meta = append(meta, r.Elapsed.Round(100*time.Millisecond).String())
	}
	fmt.Fprintf(&b, "_%s_\n\n", strings.Join(meta, " · "))
	if r.Question != "" {
		fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(r.Question, "\n", "\n> "))
	}
	if !r.OK() {
		fmt.Fprintf(&b, "**%s** %s\n\n", i18n.T("error:"), r.Error)
	}
	b.WriteString(r.Answer)
	return Doc{Title: r.Title(), Markdown: b.String()}, nil
}

// Wiki pages.

type wikiSource struct{ w wiki.Store }

func (wikiSource) ID() string    { return "wiki" }
func (wikiSource) Title() string { return i18n.T("Wiki pages") }

func (s wikiSource) List(context.Context) ([]Item, error) {
	es, err := s.w.List()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(es, func(i, j int) bool { return es[i].Updated.After(es[j].Updated) })
	out := make([]Item, 0, len(es))
	for _, e := range es {
		out = append(out, Item{ID: e.Slug + "/" + e.Recipe, Title: e.Target, Subtitle: e.Path, Tag: e.Recipe,
			Time: e.Updated, Input: first(e.Path, e.Target), Recipe: e.Recipe})
	}
	return out, nil
}

func (s wikiSource) Get(_ context.Context, id string) (Doc, error) {
	slug, rec, ok := strings.Cut(id, "/")
	if !ok {
		return Doc{}, fmt.Errorf("bad wiki id %q", id)
	}
	text, e, err := s.w.Get(slug, rec)
	if err != nil {
		return Doc{}, err
	}
	d := Doc{Title: e.Target + " · " + e.Recipe, Markdown: text}
	if fs, ok := s.w.(*wiki.FS); ok {
		d.Path = fs.Path(e.File)
	}
	return d, nil
}

// Skills.

type skillSource struct{ e *engine.Engine }

func (skillSource) ID() string    { return "skills" }
func (skillSource) Title() string { return i18n.T("Skills") }

func (s skillSource) List(context.Context) ([]Item, error) {
	var out []Item
	for _, sk := range s.e.Skills.All() {
		out = append(out, Item{ID: sk.Name, Title: sk.Name, Subtitle: sk.Description, Tag: sk.Layer})
	}
	return out, nil
}

func (s skillSource) Get(_ context.Context, id string) (Doc, error) {
	sk, ok := s.e.Skills.Get(id)
	if !ok {
		return Doc{}, fmt.Errorf("no skill %q", id)
	}
	md := fmt.Sprintf("# %s\n\n_%s · %s_\n\n%s\n\n%s", sk.Name, sk.Layer, sk.Source, sk.Description, sk.Body)
	return Doc{Title: sk.Name, Markdown: md, Path: sk.Source}, nil
}

// Recipes.

type recipeSource struct{}

func (recipeSource) ID() string    { return "recipes" }
func (recipeSource) Title() string { return i18n.T("Recipes") }

func (recipeSource) List(context.Context) ([]Item, error) {
	var out []Item
	for _, r := range recipe.All() {
		out = append(out, Item{ID: r.Name, Title: r.Name, Subtitle: i18n.T(r.Summary), Tag: string(r.Group), Recipe: r.Name})
	}
	return out, nil
}

func (recipeSource) Get(_ context.Context, id string) (Doc, error) {
	r, err := recipe.MustGet(id)
	if err != nil {
		return Doc{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\n\n", r.Name, i18n.T(r.Summary))
	fmt.Fprintf(&b, "| | |\n|---|---|\n| group | %s |\n| runner | %s |\n| needs | %s |\n| question | %s |\n| output | %s |\n\n",
		r.Group, first(r.Runner, recipe.RunAsk), r.Needs, first(r.Question, "-"), r.Output)
	fmt.Fprintf(&b, "## Instructions\n\n%s\n\n## Task\n\n`%s`\n", r.Instructions, r.Task)
	return Doc{Title: r.Name, Markdown: b.String()}, nil
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// Filter keeps items whose title, subtitle or tag contains every word of q
// (case-insensitive). Items whose title is the query come first, then
// titles that start with it, then titles that contain it, then the rest;
// each group keeps the source order.
func Filter(items []Item, q string) []Item {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return items
	}
	whole := strings.Join(words, " ")
	var groups [4][]Item
outer:
	for _, it := range items {
		title := strings.ToLower(it.Title)
		hay := title + " " + strings.ToLower(it.Subtitle+" "+it.Tag)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				continue outer
			}
		}
		rank := 3
		switch {
		case title == whole:
			rank = 0
		case strings.HasPrefix(title, whole):
			rank = 1
		case strings.Contains(title, whole):
			rank = 2
		}
		groups[rank] = append(groups[rank], it)
	}
	out := groups[0]
	for _, g := range groups[1:] {
		out = append(out, g...)
	}
	return out
}

type widthKey struct{}

// WithWidth tells sources how wide the reader is (for man pages and other
// pre-formatted text).
func WithWidth(ctx context.Context, cols int) context.Context {
	return context.WithValue(ctx, widthKey{}, cols)
}

// Width returns the width set by WithWidth, or def.
func Width(ctx context.Context, def int) int {
	if w, ok := ctx.Value(widthKey{}).(int); ok && w > 0 {
		return w
	}
	return def
}
