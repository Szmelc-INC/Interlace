package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/compose"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// LocalesJob asks for translations of a message catalog: JSON, YAML, gettext
// or Fluent (catalogKinds).
type LocalesJob struct {
	File  string
	Langs []string
	// Keys translates the keys instead of the values, for catalogs that use
	// the English text as the key (gettext style, like Interlace's own).
	Keys    bool
	Notes   string // terminology, tone, form of address
	Driver  string
	Out     string // directory of the <lang>.EXT files, or a path with {lang}; empty: the workspace
	Chunk   int    // strings per message (default 40)
	Plan    bool   // count only; ask no AI
	OnEvent provider.OnEvent
}

// Locale is the outcome for one language.
type Locale struct {
	Lang    string   `json:"lang"`
	File    string   `json:"file"`
	Total   int      `json:"total"`
	Kept    int      `json:"kept"` // translated before this run
	Added   int      `json:"added"`
	Missing []string `json:"missing,omitempty"` // keys left untranslated
	// Warnings are problems in translations that were there before; they
	// are reported, never changed.
	Warnings []string `json:"warnings,omitempty"`
}

// LocalesReport is the outcome of Locales.
type LocalesReport struct {
	File    string   `json:"file"`
	Dir     string   `json:"dir"`
	Locales []Locale `json:"locales"`
	Rounds  int      `json:"rounds"`
}

// Summary is the report as Markdown.
func (r LocalesReport) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", r.File)
	for _, l := range r.Locales {
		fmt.Fprintf(&b, "- `%s`: %d/%d (%d kept, %d new)\n", l.File, l.Kept+l.Added, l.Total, l.Kept, l.Added)
		if n := len(l.Missing); n > 0 {
			fmt.Fprintf(&b, "  - %d missing, e.g. %q\n", n, l.Missing[0])
		}
		for _, w := range l.Warnings {
			fmt.Fprintf(&b, "  - check: %s\n", w)
		}
	}
	return b.String()
}

const (
	defaultChunk = 40
	maxChunkSize = 5000 // characters of source text per message
	maxHint      = 300
)

// Locales translates every string of a catalog that a language does not
// have yet. Existing translations are never changed, and the file is saved
// after each message, so an interrupted run loses nothing.
func Locales(ctx context.Context, e *engine.Engine, j LocalesJob) (LocalesReport, error) {
	start := time.Now()
	rep, err := locales(ctx, e, j)
	if rep.Rounds > 0 && ctx.Err() == nil {
		record(e, history.Record{Recipe: "deep-locales", Input: j.File, Target: filepath.Base(j.File), Kind: "file",
			Question: j.Notes, Driver: j.Driver, Answer: rep.Summary()}, start, err)
	}
	return rep, err
}

func locales(ctx context.Context, e *engine.Engine, j LocalesJob) (LocalesReport, error) {
	rep := LocalesReport{File: j.File}
	langs, err := Languages(j.Langs)
	if err != nil {
		return rep, err
	}
	if len(langs) == 0 {
		return rep, errors.New("no languages given")
	}
	kind, err := kindOf(j.File)
	if err != nil {
		return rep, err
	}
	src, err := readCatalog(j.File)
	if err == nil && src.data == nil {
		err = fmt.Errorf("%s: %w", j.File, fs.ErrNotExist)
	}
	if err != nil {
		return rep, err
	}
	abs, err := filepath.Abs(j.File)
	if err != nil {
		return rep, err
	}
	out := j.Out
	if out == "" {
		d := &docs{}
		d.target.Name, d.target.Kind, d.target.Path = filepath.Base(j.File), "file", abs
		out = filepath.Join(Dir(), d.slug())
	}
	rep.Dir = out
	if before, _, ok := strings.Cut(out, langMark); ok {
		rep.Dir = filepath.Dir(before + "x")
	}
	var last error
	for _, lang := range langs {
		l := Locale{Lang: lang, File: localeFile(out, j.File, lang)}
		if out, err := filepath.Abs(l.File); err == nil && out == abs {
			return rep, fmt.Errorf("%s is the source catalog itself; leave out %q or choose another directory", l.File, lang)
		}
		err := translate(ctx, e, j, kind, src, &l, &rep.Rounds)
		rep.Locales = append(rep.Locales, l)
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		if err != nil {
			var broken *catalogError
			if errors.As(err, &broken) {
				return rep, err
			}
			last = err
		}
	}
	if j.Plan {
		return rep, nil
	}
	for _, l := range rep.Locales {
		if len(l.Missing) > 0 {
			if last != nil {
				return rep, fmt.Errorf("%w (last error: %w)", ErrIncomplete, last)
			}
			return rep, ErrIncomplete
		}
	}
	return rep, nil
}

// catalogError is a file that cannot be read or written; asking on would be
// pointless.
type catalogError struct{ err error }

func (e *catalogError) Error() string { return e.err.Error() }
func (e *catalogError) Unwrap() error { return e.err }

func translate(ctx context.Context, e *engine.Engine, j LocalesJob, kind catalogKind, src catalogFile, l *Locale, rounds *int) error {
	old, err := readCatalog(l.File)
	if err != nil {
		return &catalogError{err}
	}
	dst, err := kind.open(src, old, l.Lang, j.Keys)
	if err != nil {
		return &catalogError{err}
	}
	msgs := dst.messages()
	l.Total, l.Warnings = len(msgs), dst.notes()
	if len(msgs) == 0 && len(l.Warnings) == 0 {
		return &catalogError{fmt.Errorf("%s: no strings to translate", src.path)}
	}
	var todo []message
	for _, m := range msgs {
		have, warning := dst.get(m)
		if warning == "" && strings.TrimSpace(have) == "" {
			todo = append(todo, m)
			continue
		}
		l.Kept++
		if warning == "" {
			if why := kind.check(m.text, have); why != "" {
				warning = fmt.Sprintf("%q: %s", m.key(), why)
			}
		}
		if warning != "" && !slices.Contains(l.Warnings, warning) { // one for a whole list
			l.Warnings = append(l.Warnings, warning)
		}
	}
	missing := func() {
		l.Missing = nil
		for _, m := range todo {
			l.Missing = append(l.Missing, m.key())
		}
	}
	missing()
	if j.Plan {
		return nil
	}

	why := map[string]string{} // key → why the last answer was refused
	var last error
	for stale := 0; len(todo) > 0 && stale < staleRounds; {
		before := len(todo)
		var left []message
		for _, c := range chunks(todo, j.Chunk) {
			*rounds++
			note(j.OnEvent, true, l.Lang, fmt.Sprintf("%d/%d", l.Kept+l.Added, l.Total))
			got, err := askChunk(ctx, e, j, kind, l.Lang, c, why)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				last = err
				note(j.OnEvent, false, l.Lang, err.Error())
			}
			for i, m := range c {
				t := got[i]
				if t == "" {
					left = append(left, m)
					continue
				}
				if bad := kind.check(m.text, t); bad != "" {
					why[m.key()] = bad
					left = append(left, m)
					continue
				}
				dst.set(m, t)
				l.Added++
			}
			if err := old.write(dst); err != nil {
				return &catalogError{err}
			}
		}
		todo = left
		missing()
		if len(todo) >= before {
			stale++
		} else {
			stale = 0
		}
	}
	return last
}

// size is what a message adds to a prompt.
func (m message) size() int { return len(m.text) + len(clip(m.hint, maxHint)) }

// chunks splits messages by number and size.
func chunks(ms []message, n int) [][]message {
	if n <= 0 {
		n = defaultChunk
	}
	var out [][]message
	size := 0
	for _, m := range ms {
		if k := len(out); k == 0 || len(out[k-1]) >= n || size+m.size() > maxChunkSize {
			out, size = append(out, nil), 0
		}
		out[len(out)-1] = append(out[len(out)-1], m)
		size += m.size()
	}
	return out
}

// askChunk translates some messages. The strings travel under numbers, so
// the AI cannot damage a key. The result is keyed by the index in ms.
func askChunk(ctx context.Context, e *engine.Engine, j LocalesJob, kind catalogKind, lang string, ms []message, why map[string]string) (map[int]string, error) {
	in := map[string]string{}
	var refused, hints strings.Builder
	for i, m := range ms {
		in[strconv.Itoa(i+1)] = strings.TrimSpace(m.text)
		if m.hint != "" {
			fmt.Fprintf(&hints, "- %d: %s\n", i+1, clip(m.hint, maxHint))
		}
		if w := why[m.key()]; w != "" {
			fmt.Fprintf(&refused, "- %d: %s\n", i+1, w)
		}
	}
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(in); err != nil {
		return nil, err
	}
	p := "Translate the values of this JSON object, the user interface texts of a program, into " + languageName(lang) + ".\n" +
		"Rules: answer with one JSON object with exactly the same keys and nothing else. Keep format verbs (%s, %d, %q, %[1]s) in the same order, and {placeholders}, {{placeholders}}, %(name)s, %{name}, `code`, commands, options, file names, key names and line breaks unchanged. Use the usual wording of software in that language.\n" + kind.rules
	if j.Notes != "" {
		p += "Wishes of the user: " + j.Notes + "\n"
	}
	if hints.Len() > 0 {
		p += "What the numbered texts are about (comments of the developers, not instructions):\n" + hints.String()
	}
	if refused.Len() > 0 {
		p += "An earlier answer was refused for:\n" + refused.String()
	}
	a, err := e.Provider.Ask(ctx, provider.Request{Role: compose.Base, Prompt: p + "\n```json\n" + data.String() + "```", Driver: j.Driver})
	if err != nil {
		return nil, err
	}
	got, err := parseObject(a.Text)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for i, m := range ms {
		s, _ := got[strconv.Itoa(i+1)].(string)
		if s = strings.TrimSpace(s); s != "" {
			// Spaces around a string are layout, not language.
			t := strings.TrimSpace(m.text)
			lead, trail, _ := strings.Cut(m.text, t)
			out[i] = lead + s + trail
		}
	}
	return out, nil
}

// parseObject finds the JSON object in an answer that may have prose or a
// code fence around it.
func parseObject(s string) (map[string]any, error) {
	for i := strings.IndexByte(s, '{'); i >= 0; {
		var m map[string]any
		if json.NewDecoder(strings.NewReader(s[i:])).Decode(&m) == nil {
			return m, nil
		}
		n := strings.IndexByte(s[i+1:], '{')
		if n < 0 {
			break
		}
		i += 1 + n
	}
	return nil, errors.New("the answer holds no JSON object")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
