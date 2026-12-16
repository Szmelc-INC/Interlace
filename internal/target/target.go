// Package target finds out what a thing is: a project directory, a file, a
// program on PATH. The result is a Target, the facts every other stage uses.
// New kinds (URLs, packages, services) plug in with Register.
package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/policy"
)

// Kind is what a target is.
type Kind string

const (
	KindDir    Kind = "dir"
	KindFile   Kind = "file"
	KindBinary Kind = "binary"
)

// Doc is a piece of text gathered about the target (a README, a man page).
type Doc struct {
	Source    string `json:"source"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Target is everything known about the thing Interlace works with.
type Target struct {
	Input     string   `json:"input"`
	Name      string   `json:"name"`
	Kind      Kind     `json:"kind"`
	Path      string   `json:"path,omitempty"`
	Languages []string `json:"languages,omitempty"`
	Markers   []string `json:"markers,omitempty"`
	Files     []string `json:"files,omitempty"`
	FileCount int      `json:"file_count,omitempty"`
	Docs      []Doc    `json:"docs,omitempty"`
	Notes     []string `json:"notes,omitempty"`
}

// Options bound how much a detector reads.
type Options struct {
	Policy      policy.Level
	MaxFiles    int // files listed (not read)
	MaxDocBytes int // per document
	MaxDocs     int
}

// DefaultOptions are sane bounds for prompt-sized context.
func DefaultOptions() Options {
	return Options{Policy: policy.Read, MaxFiles: 200, MaxDocBytes: 6000, MaxDocs: 8}
}

// Detector recognizes one kind of target. Detect returns ok=false when the
// input is not its kind, so the next detector is tried.
type Detector interface {
	Name() string
	Detect(ctx context.Context, input string, o Options) (t Target, ok bool, err error)
}

type entry struct {
	order int
	d     Detector
}

var detectors []entry

// Register adds a detector. Lower order runs first.
func Register(order int, d Detector) {
	detectors = append(detectors, entry{order, d})
	sort.SliceStable(detectors, func(i, j int) bool { return detectors[i].order < detectors[j].order })
}

// ErrUnknown is returned when no detector recognizes the input.
var ErrUnknown = errors.New("not a file, directory or program on PATH")

// Inspect runs the detectors in order and returns the first match.
func Inspect(ctx context.Context, input string, o Options) (Target, error) {
	if strings.TrimSpace(input) == "" {
		input = "."
	}
	d := DefaultOptions()
	if o.MaxFiles <= 0 {
		o.MaxFiles = d.MaxFiles
	}
	if o.MaxDocBytes <= 0 {
		o.MaxDocBytes = d.MaxDocBytes
	}
	if o.MaxDocs <= 0 {
		o.MaxDocs = d.MaxDocs
	}
	for _, e := range detectors {
		t, ok, err := e.d.Detect(ctx, input, o)
		if err != nil {
			return Target{}, fmt.Errorf("%s: %w", e.d.Name(), err)
		}
		if ok {
			t.Input = input
			return t, nil
		}
	}
	return Target{}, fmt.Errorf("%q: %w", input, ErrUnknown)
}

// Summary is a short human description, e.g. "dir · go, shell · go, nix".
func (t Target) Summary() string {
	parts := []string{string(t.Kind)}
	if len(t.Languages) > 0 {
		parts = append(parts, strings.Join(t.Languages, ", "))
	}
	if len(t.Markers) > 0 {
		parts = append(parts, strings.Join(t.Markers, ", "))
	}
	return strings.Join(parts, " · ")
}

func addUnique(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func clip(s string, n int) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s, false
	}
	cut := n
	for cut > 0 && cut < len(s) && (s[cut]&0xC0) == 0x80 { // keep UTF-8 whole
		cut--
	}
	return s[:cut], true
}

// readDoc reads a text file, refusing binaries and empty files.
func readDoc(path, source string, max int) (Doc, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Doc{}, false
	}
	defer f.Close()
	buf := make([]byte, max+1)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	if n == 0 || strings.IndexByte(string(buf), 0) >= 0 {
		return Doc{}, false
	}
	text, cut := clip(string(buf), max)
	if text == "" {
		return Doc{}, false
	}
	return Doc{Source: source, Text: text, Truncated: cut || n > max}, true
}
