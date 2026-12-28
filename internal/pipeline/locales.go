package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/compose"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// LocalesJob asks for translations of a JSON message catalog: an object of
// strings, nested as deep as it likes.
type LocalesJob struct {
	File  string
	Langs []string
	// Keys translates the keys instead of the values, for catalogs that use
	// the English text as the key (gettext style, like Interlace's own).
	Keys    bool
	Notes   string // terminology, tone, form of address
	Driver  string
	Out     string // directory of the <lang>.json files; empty: the workspace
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
)

// message is one string of a catalog.
type message struct {
	path []string
	text string // what to translate
}

func (m message) key() string { return strings.Join(m.path, " › ") }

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
	src, err := readCatalog(j.File)
	if err != nil {
		return rep, err
	}
	msgs := messages(src, nil, j.Keys)
	if len(msgs) == 0 {
		return rep, fmt.Errorf("%s: no strings to translate", j.File)
	}
	abs, err := filepath.Abs(j.File)
	if err != nil {
		return rep, err
	}
	rep.Dir = j.Out
	if rep.Dir == "" {
		d := &docs{}
		d.target.Name, d.target.Kind, d.target.Path = filepath.Base(j.File), "file", abs
		rep.Dir = filepath.Join(Dir(), d.slug())
	}
	var last error
	for _, lang := range langs {
		l := Locale{Lang: lang, File: filepath.Join(rep.Dir, lang+".json"), Total: len(msgs)}
		if out, err := filepath.Abs(l.File); err == nil && out == abs {
			return rep, fmt.Errorf("%s is the source catalog itself; leave out %q or choose another directory", l.File, lang)
		}
		err := translate(ctx, e, j, src, msgs, &l, &rep.Rounds)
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

func readCatalog(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, &catalogError{err}
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, &catalogError{fmt.Errorf("%s: not a JSON object of strings: %w", path, err)}
	}
	return m, nil
}

func writeCatalog(path string, m map[string]any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return &catalogError{err}
	}
	if err := writeFile(path, b.Bytes()); err != nil {
		return &catalogError{err}
	}
	return nil
}

// messages lists the strings of a catalog in key order.
func messages(m map[string]any, at []string, keys bool) []message {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	var out []message
	for _, k := range names {
		path := append(slices.Clone(at), k)
		switch v := m[k].(type) {
		case string:
			text := v
			if keys {
				text = k
			}
			if strings.TrimSpace(text) != "" {
				out = append(out, message{path, text})
			}
		case map[string]any:
			out = append(out, messages(v, path, keys)...)
		}
	}
	return out
}

func get(m map[string]any, path []string) string {
	for _, k := range path[:len(path)-1] {
		m, _ = m[k].(map[string]any)
	}
	s, _ := m[path[len(path)-1]].(string)
	return s
}

func set(m map[string]any, path []string, v string) {
	for _, k := range path[:len(path)-1] {
		next, ok := m[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[k] = next
		}
		m = next
	}
	m[path[len(path)-1]] = v
}

// others copies what is not text (numbers, lists, …) where dst lacks it.
func others(dst, src map[string]any) {
	for k, v := range src {
		switch v := v.(type) {
		case string:
		case map[string]any:
			if _, ok := dst[k]; !ok {
				dst[k] = map[string]any{}
			}
			if sub, ok := dst[k].(map[string]any); ok {
				others(sub, v)
			}
		default:
			if _, ok := dst[k]; !ok {
				dst[k] = v
			}
		}
	}
}

func translate(ctx context.Context, e *engine.Engine, j LocalesJob, src map[string]any, msgs []message, l *Locale, rounds *int) error {
	dst := map[string]any{}
	if _, err := os.Stat(l.File); err == nil {
		if dst, err = readCatalog(l.File); err != nil {
			return err
		}
		if dst == nil { // the file holds null
			dst = map[string]any{}
		}
	}
	var todo []message
	for _, m := range msgs {
		old := get(dst, m.path)
		if strings.TrimSpace(old) == "" {
			todo = append(todo, m)
			continue
		}
		l.Kept++
		if why := badTranslation(m.text, old); why != "" {
			l.Warnings = append(l.Warnings, fmt.Sprintf("%q: %s", m.key(), why))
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
	others(dst, src)

	why := map[string]string{} // key → why the last answer was refused
	var last error
	for stale := 0; len(todo) > 0 && stale < staleRounds; {
		before := len(todo)
		var left []message
		for _, c := range chunks(todo, j.Chunk) {
			*rounds++
			note(j.OnEvent, true, l.Lang, fmt.Sprintf("%d/%d", l.Kept+l.Added, l.Total))
			got, err := askChunk(ctx, e, j, l.Lang, c, why)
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
				if bad := badTranslation(m.text, t); bad != "" {
					why[m.key()] = bad
					left = append(left, m)
					continue
				}
				set(dst, m.path, t)
				l.Added++
			}
			if err := writeCatalog(l.File, dst); err != nil {
				return err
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

// chunks splits messages by number and size.
func chunks(ms []message, n int) [][]message {
	if n <= 0 {
		n = defaultChunk
	}
	var out [][]message
	size := 0
	for _, m := range ms {
		if k := len(out); k == 0 || len(out[k-1]) >= n || size+len(m.text) > maxChunkSize {
			out, size = append(out, nil), 0
		}
		out[len(out)-1] = append(out[len(out)-1], m)
		size += len(m.text)
	}
	return out
}

// askChunk translates some messages. The strings travel under numbers, so
// the AI cannot damage a key. The result is keyed by the index in ms.
func askChunk(ctx context.Context, e *engine.Engine, j LocalesJob, lang string, ms []message, why map[string]string) (map[int]string, error) {
	in := map[string]string{}
	var refused strings.Builder
	for i, m := range ms {
		in[strconv.Itoa(i+1)] = strings.TrimSpace(m.text)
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
		"Rules: answer with one JSON object with exactly the same keys and nothing else. Keep format verbs (%s, %d, %q, %[1]s) in the same order, and {placeholders}, {{placeholders}}, `code`, commands, options, file names, key names and line breaks unchanged. Use the usual wording of software in that language.\n"
	if j.Notes != "" {
		p += "Wishes of the user: " + j.Notes + "\n"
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

var (
	// No space flag: "100% done" is prose, not a verb.
	verbRe  = regexp.MustCompile(`%(\[\d+\])?[-+#0]*(\d+|\*)?(\.(\d+|\*))?[a-zA-Z%]`)
	braceRe = regexp.MustCompile(`\{\{[^{}]*\}\}|\$?\{[^{}\s]*\}`)
)

// badTranslation says why t cannot stand for s, or "".
func badTranslation(s, t string) string {
	if want, have := verbRe.FindAllString(s, -1), verbRe.FindAllString(t, -1); !slices.Equal(want, have) {
		return fmt.Sprintf("format verbs must be [%s] in this order, not [%s]", strings.Join(want, " "), strings.Join(have, " "))
	}
	want, have := braceRe.FindAllString(s, -1), braceRe.FindAllString(t, -1)
	slices.Sort(want)
	slices.Sort(have)
	if !slices.Equal(want, have) {
		return fmt.Sprintf("placeholders must be [%s], not [%s]", strings.Join(want, " "), strings.Join(have, " "))
	}
	if a, b := strings.Count(s, "\n"), strings.Count(t, "\n"); (a == 0) != (b == 0) {
		return fmt.Sprintf("%d line breaks, the original has %d", b, a)
	}
	return ""
}
