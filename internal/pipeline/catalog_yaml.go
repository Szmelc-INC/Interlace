package pipeline

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// A YAML file that exists keeps its layout (empty lines, list indentation,
// quotes): only what changed is written into its text. The encoder, which
// lays the whole file out anew, writes new files and is the way out when the
// text cannot be changed in place.

var errSplice = errors.New("cannot be changed in place")

// layout is the text of a YAML file and its nodes as they were read. yaml.v3
// tells where a node starts, but not where it ends.
type layout struct {
	text  string
	lines []int // offsets of the line starts, and of the end
	nodes map[*yaml.Node]yaml.Node
}

func newLayout(text string, doc *yaml.Node) *layout {
	l := &layout{text: text, nodes: map[*yaml.Node]yaml.Node{}}
	var add func(n *yaml.Node)
	add = func(n *yaml.Node) {
		c := *n
		c.Content = slices.Clone(n.Content) // the tree inserts in place
		l.nodes[n] = c
		for _, k := range n.Content {
			add(k)
		}
	}
	add(doc)
	return l
}

func (t *tree) encodeYAML() ([]byte, error) {
	if t.old != nil {
		if s, err := t.splice(); err == nil {
			return []byte(s), nil
		}
	}
	b, err := t.render(t.doc)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b, new(yaml.Node)); err != nil {
		return nil, fmt.Errorf("the result would not be valid: %w", err)
	}
	return b, nil
}

func (t *tree) render(n *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(len(t.indent))
	err := errors.Join(enc.Encode(n), enc.Close())
	return b.Bytes(), err
}

// edit replaces text[from:to].
type edit struct {
	from, to int
	s        string
}

type splicer struct {
	*layout
	t     *tree
	edits []edit
}

// splice returns the old text with the changes of the tree. The result is
// read again: it must hold exactly what the tree holds.
func (t *tree) splice() (string, error) {
	l := *t.old
	if !l.changed(t.doc) {
		return l.text, nil
	}
	if !strings.HasSuffix(l.text, "\n") {
		l.text += "\n"
	}
	l.lines = []int{0}
	for i := range len(l.text) {
		if l.text[i] == '\n' {
			l.lines = append(l.lines, i+1)
		}
	}
	s := &splicer{layout: &l, t: t}
	if err := s.node(t.doc.Content[0], 1, len(l.lines)); err != nil {
		return "", err
	}
	// Stable: of two at one place the inner one was found first.
	slices.SortStableFunc(s.edits, func(a, b edit) int { return cmp.Compare(a.from, b.from) })
	var b strings.Builder
	at := 0
	for _, e := range s.edits {
		if e.from < at {
			return "", errSplice
		}
		b.WriteString(l.text[at:e.from] + e.s)
		at = e.to
	}
	b.WriteString(l.text[at:])
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(b.String()), &doc); err != nil || !equalNodes(&doc, t.doc) {
		return "", errSplice
	}
	return b.String(), nil
}

func equalNodes(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.Value == b.Value && (a.Kind == yaml.DocumentNode || a.ShortTag() == b.ShortTag()) &&
		slices.EqualFunc(a.Content, b.Content, equalNodes)
}

func (l *layout) changed(n *yaml.Node) bool {
	old, ok := l.nodes[n]
	return !ok || n.Kind != old.Kind || n.Tag != old.Tag || n.Value != old.Value || n.Style != old.Style ||
		!slices.Equal(n.Content, old.Content) || slices.ContainsFunc(n.Content, l.changed)
}

// node writes the changes in a node that was in the file. col is the column
// of the collection it is in, next the line where something else starts.
func (s *splicer) node(n *yaml.Node, col, next int) error {
	if !s.changed(n) {
		return nil
	}
	old := s.nodes[n]
	switch {
	case old.Kind == yaml.ScalarNode || old.Style&yaml.FlowStyle != 0:
		return s.replace(n, old, col)
	case n.Kind != old.Kind:
		return errSplice
	case n.Kind == yaml.SequenceNode:
		for i, c := range n.Content {
			if _, ok := s.nodes[c]; !ok {
				return errSplice
			}
			end := next
			if i+1 < len(n.Content) {
				end = s.nodes[n.Content[i+1]].Line
			}
			if err := s.node(c, old.Column, end); err != nil {
				return err
			}
		}
		return nil
	}
	added := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	last := 0 // line of the last key that was in the file
	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		was, ok := s.nodes[k]
		if !ok {
			added.Content = append(added.Content, k, v)
			continue
		}
		if err := s.insert(added, old.Column, last, was.Line, &was); err != nil {
			return err
		}
		added.Content, last = nil, was.Line
		end := next
		for j := i + 2; j < len(n.Content); j += 2 {
			if after, ok := s.nodes[n.Content[j]]; ok {
				end = after.Line
				break
			}
		}
		if err := s.node(v, old.Column, end); err != nil {
			return err
		}
	}
	return s.insert(added, old.Column, last, next, nil)
}

// insert adds new keys to a block mapping: behind the key of the line last,
// or if there is none before the key first. next is the line of what follows.
func (s *splicer) insert(added *yaml.Node, col, last, next int, first *yaml.Node) error {
	if len(added.Content) == 0 {
		return nil
	}
	b, err := s.t.render(added)
	if err != nil {
		return err
	}
	in := strings.Repeat(" ", col-1)
	text := indentLines(string(b), in)
	if last > 0 {
		line := next - 1
		for line > last && s.between(line, col) {
			line--
		}
		s.add(s.lines[line], s.lines[line], text)
		return nil
	}
	if first == nil {
		return errSplice
	}
	at, err := s.offset(first)
	if err != nil {
		return err
	}
	if strings.TrimSpace(s.text[s.lines[next-1]:at]) != "" { // "- key: value"
		s.add(at, at, strings.TrimPrefix(text, in)+in)
		return nil
	}
	line := next // above the comment of the key
	for line > 1 && strings.HasPrefix(strings.TrimSpace(s.line(line-1)), "#") && s.between(line-1, col) {
		line--
	}
	s.add(s.lines[line-1], s.lines[line-1], text)
	return nil
}

// replace writes a value in the place of an empty one or of a flow
// collection.
func (s *splicer) replace(n *yaml.Node, old yaml.Node, col int) error {
	from, err := s.offset(&old)
	if err != nil {
		return err
	}
	to, err := s.end(from, old)
	if err != nil {
		return err
	}
	c := *n // its comments are in the text
	c.HeadComment, c.LineComment, c.FootComment = "", "", ""
	b, err := s.t.render(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{text("k"), &c}})
	if err != nil {
		return err
	}
	v, ok := strings.CutPrefix(string(b), "k:")
	if !ok {
		return errSplice
	}
	head, body, _ := strings.Cut(v, "\n")
	head = strings.TrimSpace(head)
	if head != "" && from > 0 && !strings.ContainsRune(" \n", rune(s.text[from-1])) {
		head = " " + head
	}
	s.add(from, to, head)
	if body != "" { // behind a comment on the line
		eol := to + strings.IndexByte(s.text[to:], '\n') + 1
		s.add(eol, eol, indentLines(body, strings.Repeat(" ", col-1)))
	}
	return nil
}

func (s *splicer) add(from, to int, text string) { s.edits = append(s.edits, edit{from, to, text}) }

// line returns a line, counted from 1.
func (s *splicer) line(n int) string { return s.text[s.lines[n-1]:s.lines[n]] }

// between reports whether a line is no part of the value above it: empty, or
// a comment not deeper than the keys (a deeper one may be text of a block).
func (s *splicer) between(line, col int) bool {
	l := s.line(line)
	t := strings.TrimSpace(l)
	return t == "" || t == "..." || t[0] == '#' && len(l)-len(strings.TrimLeft(l, " ")) < col
}

// offset is where a node starts; columns count characters.
func (s *splicer) offset(n *yaml.Node) (int, error) {
	if n.Line < 1 || n.Line >= len(s.lines) {
		return 0, errSplice
	}
	at := s.lines[n.Line-1]
	for range n.Column - 1 {
		if at >= len(s.text) || s.text[at] == '\n' {
			return 0, errSplice
		}
		_, size := utf8.DecodeRuneInString(s.text[at:])
		at += size
	}
	return at, nil
}

// end is where a flow collection, a quoted text or a plain one that starts
// at from ends.
func (s *splicer) end(from int, n yaml.Node) (int, error) {
	if n.Kind == yaml.ScalarNode && n.Style == 0 {
		if !strings.HasPrefix(s.text[from:], n.Value) {
			return 0, errSplice
		}
		return from + len(n.Value), nil
	}
	depth, token := 0, true // token: a new one can start here
	for i := from; i < len(s.text); i++ {
		c := s.text[i]
		switch {
		case token && (c == '"' || c == '\''):
			for i++; i < len(s.text) && s.text[i] != c; i++ {
				if c == '"' && s.text[i] == '\\' {
					i++
				}
			}
			// '' in single quotes is a quote: the next one goes on.
			token = c == '\'' && strings.HasPrefix(s.text[min(i+1, len(s.text)):], "'")
			if depth == 0 && !token {
				return min(i+1, len(s.text)), nil
			}
		case c == '[' || c == '{':
			depth++
			token = true
		case c == ']' || c == '}':
			if depth--; depth == 0 {
				return i + 1, nil
			}
			token = false
		case c == '#' && strings.ContainsRune(" \t\n", rune(s.text[i-1])):
			i += strings.IndexByte(s.text[i:], '\n')
		case c == ',' || c == ':':
			token = true
		case !strings.ContainsRune(" \t\n", rune(c)):
			token = false
		}
		if depth == 0 && !token {
			break
		}
	}
	return 0, errSplice
}

// indentLines puts in before every line that is not empty.
func indentLines(s, in string) string {
	var b strings.Builder
	for l := range strings.Lines(s) {
		if l != "\n" {
			b.WriteString(in)
		}
		b.WriteString(l)
	}
	return b.String()
}
