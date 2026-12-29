package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// catalog is the message file of one language while it is being filled from
// a source catalog. What it does not change it writes back as it was.
type catalog interface {
	// messages lists what the language needs, in the order of the source.
	messages() []message
	// get returns the text the language has. A blank one without a warning
	// is missing; a warning is for a person, and what it is about is left
	// alone.
	get(message) (text, warning string)
	// set adds the translation of a message get found empty.
	set(message, string)
	// notes are messages that cannot be translated, and why.
	notes() []string
	encode() ([]byte, error)
}

// message is one text of a catalog.
type message struct {
	path []string
	text string // what to translate
	hint string // what the AI should know about it: a comment, a plural form
	ref  any    // the source entry, for the catalog
}

func (m message) key() string { return strings.Join(m.path, " › ") }

// catalogFile is a file as read; data is nil when there is none.
type catalogFile struct {
	path string
	data []byte
}

// catalogKind is one file format of catalogs. A new one is a new row of
// catalogKinds.
type catalogKind struct {
	exts  []string // of source files; the first of the row or the source's own is written
	rules string   // for the AI, on top of the common ones
	// check says why t cannot stand for s, or "".
	check func(s, t string) string
	open  func(src, old catalogFile, lang string, keys bool) (catalog, error)
}

var catalogKinds = []catalogKind{
	{exts: []string{".json"}, check: badTranslation, open: openTree(parseJSON)},
	{exts: []string{".yaml", ".yml"}, check: badTranslation, open: openTree(parseYAML)},
	{exts: []string{".po", ".pot"}, check: badTranslation, open: openPO},
	{exts: []string{".ftl"}, check: badFluent, open: openFluent, rules: "The values are Fluent (FTL) patterns: keep everything in { } such as { $name }, { -term } and { NUMBER($n) } unchanged. " +
		"In a selection `{ $n ->` translate only the texts after [key], keep it on separate lines with exactly one *[default], and for numbers use the CLDR plural categories of the language as keys.\n"},
}

// CatalogExts lists the file extensions Locales knows, without dots.
func CatalogExts() []string {
	var out []string
	for _, k := range catalogKinds {
		for _, e := range k.exts {
			out = append(out, e[1:])
		}
	}
	return out
}

func kindOf(path string) (catalogKind, error) {
	ext := strings.ToLower(filepath.Ext(path))
	for _, k := range catalogKinds {
		if slices.Contains(k.exts, ext) {
			return k, nil
		}
	}
	return catalogKind{}, fmt.Errorf("%s: unknown kind of catalog (known: %s)", path, strings.Join(CatalogExts(), ", "))
}

// langMark in an output path stands for the language.
const langMark = "{lang}"

// localeFile is where the catalog of a language goes.
func localeFile(out, src, lang string) string {
	if strings.Contains(out, langMark) {
		return strings.ReplaceAll(out, langMark, lang)
	}
	ext := filepath.Ext(src)
	if strings.EqualFold(ext, ".pot") {
		ext = ".po"
	}
	return filepath.Join(out, lang+ext)
}

// readCatalog reads a text file; a missing one has no data.
func readCatalog(path string) (catalogFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return catalogFile{path: path}, err
	}
	if !utf8.Valid(b) {
		return catalogFile{}, fmt.Errorf("%s: not UTF-8 text", path)
	}
	return catalogFile{path, bytes.TrimPrefix(b, []byte("\uFEFF"))}, nil
}

// text returns the text of a file without carriage returns.
func (f catalogFile) text() string { return strings.ReplaceAll(string(f.data), "\r\n", "\n") }

// write encodes a catalog, with the line ends the file had.
func (f catalogFile) write(c catalog) error {
	b, err := c.encode()
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	if bytes.Contains(f.data, []byte("\r\n")) {
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	}
	return writeFile(f.path, b)
}

// spot is where the i-th of n source items belongs among the items of a
// file, found returning the position of a source item there or -1: after the
// nearest item before it, else before the nearest one after it, else end.
func spot(i, n, end int, found func(int) int) int {
	for k := i - 1; k >= 0; k-- {
		if at := found(k); at >= 0 {
			return at + 1
		}
	}
	for k := i + 1; k < n; k++ {
		if at := found(k); at >= 0 {
			return at
		}
	}
	return end
}

var (
	// No space flag: "100% done" is prose, not a verb.
	verbRe = regexp.MustCompile(`%(\[\d+\])?[-+#0]*(\d+|\*)?(\.(\d+|\*))?[a-zA-Z%]`)
	// Placeholders with a name or number may change places: %(name)s, %1$s,
	// {{ x }}, {x}, ${x}, %{x}, { $x }.
	nameRe = regexp.MustCompile(`%\([^()\s]+\)[-+#0]*\d*(\.\d+)?[a-zA-Z]|%\d+\$[-+#0]*\d*(\.\d+)?[a-zA-Z@]|\{\{[^{}]*\}\}|[$%]?\{[^{}\s]*\}|\{\s+\$?[\w.-]+\s+\}`)
	spaces = regexp.MustCompile(`\s+`)
)

func placeholders(s string) []string {
	out := nameRe.FindAllString(s, -1)
	for i := range out {
		out[i] = spaces.ReplaceAllString(out[i], "")
	}
	slices.Sort(out)
	return out
}

// badTranslation says why t cannot stand for s, or "".
func badTranslation(s, t string) string {
	if want, have := verbRe.FindAllString(s, -1), verbRe.FindAllString(t, -1); !slices.Equal(want, have) {
		return fmt.Sprintf("format verbs must be [%s] in this order, not [%s]", strings.Join(want, " "), strings.Join(have, " "))
	}
	if want, have := placeholders(s), placeholders(t); !slices.Equal(want, have) {
		return fmt.Sprintf("placeholders must be [%s], not [%s]", strings.Join(want, " "), strings.Join(have, " "))
	}
	if a, b := strings.Count(s, "\n"), strings.Count(t, "\n"); (a == 0) != (b == 0) {
		return fmt.Sprintf("%d line breaks, the original has %d", b, a)
	}
	return ""
}
