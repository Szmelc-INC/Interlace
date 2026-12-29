package pipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// tree is a JSON or YAML catalog: texts in objects and lists, nested as deep
// as it likes. yaml.Node holds both, because it keeps the order of keys (and
// the comments of YAML); JSON has its own reader and writer.
type tree struct {
	doc    *yaml.Node // the outermost object, or the YAML document around it
	root   *yaml.Node // object with the messages
	src    *tree      // what is translated; nil for a source
	keys   bool       // the keys are the texts
	json   bool
	indent string
	flow   bool                  // JSON: the whole file was on one line
	raw    map[*yaml.Node]string // JSON: strings as they were written
}

func openTree(parse func(catalogFile) (*tree, error)) func(src, old catalogFile, lang string, keys bool) (catalog, error) {
	return func(srcFile, old catalogFile, lang string, keys bool) (catalog, error) {
		src, err := parse(srcFile)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", srcFile.path, err)
		}
		if src == nil {
			return nil, fmt.Errorf("%s: empty", srcFile.path)
		}
		dst, err := parse(old)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", old.path, err)
		}
		if dst == nil {
			dst = &tree{doc: object(src.root), json: src.json, indent: src.indent, flow: src.flow, raw: map[*yaml.Node]string{}}
			dst.root = dst.doc
			if src.doc.Kind == yaml.DocumentNode {
				dst.doc = &yaml.Node{Kind: yaml.DocumentNode, HeadComment: src.doc.HeadComment, Content: []*yaml.Node{dst.root}}
			}
		}
		dst.src, dst.keys = src, keys
		// Rails style: everything is under the code of the language.
		if len(src.root.Content) == 2 && src.root.Content[1].Kind == yaml.MappingNode && namesLanguage(srcFile.path, src.root.Content[0].Value) {
			name := clone(src.root.Content[0]) // with its comments
			name.Value = lang
			src.root = src.root.Content[1]
			at := child(dst.root, lang)
			if at == nil {
				at = object(src.root)
				dst.root.Content = append(dst.root.Content, name, at)
			} else if at.Kind != yaml.MappingNode {
				if at.ShortTag() != "!!null" {
					return nil, fmt.Errorf("%s: %q holds no messages", old.path, lang)
				}
				*at = *object(src.root)
			}
			dst.root = at
		}
		dst.merge(dst.root, src.root)
		return dst, nil
	}
}

// namesLanguage reports whether key is a language code that the file name
// ends with: en in en.yml and devise.en.yml.
func namesLanguage(path, key string) bool {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rest, ok := strings.CutSuffix(stem, key)
	return ok && langCode.MatchString(key) && (rest == "" || strings.ContainsAny(rest[len(rest)-1:], "._-"))
}

func isText(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" }

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

func text(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// object returns an empty container like n.
func object(n *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: n.Kind, Tag: n.Tag, Style: n.Style, HeadComment: n.HeadComment, LineComment: n.LineComment, FootComment: n.FootComment}
}

func clone(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = nil
	for _, k := range n.Content {
		c.Content = append(c.Content, clone(k))
	}
	return &c
}

// find returns the index of a key in an object; the last one counts.
func find(n *yaml.Node, key string) int {
	for i := len(n.Content) - 2; i >= 0; i -= 2 {
		if n.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// child returns the value under a key or list index, or nil.
func child(n *yaml.Node, key string) *yaml.Node {
	switch n.Kind {
	case yaml.MappingNode:
		if i := find(n, key); i >= 0 {
			return n.Content[i+1]
		}
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(n.Content) {
			return n.Content[i]
		}
	}
	return nil
}

// insert adds a key of the source object where it belongs.
func insert(dst, src *yaml.Node, key string, v *yaml.Node) {
	i := find(src, key)
	at := spot(i/2, len(src.Content)/2, len(dst.Content)/2, func(k int) int {
		if x := find(dst, src.Content[2*k].Value); x >= 0 {
			return x / 2
		}
		return -1
	})
	dst.Content = slices.Insert(dst.Content, 2*at, clone(src.Content[i]), v)
}

// texts reports whether there is something to translate in n.
func texts(n *yaml.Node) bool {
	if isText(n) {
		return strings.TrimSpace(n.Value) != ""
	}
	for i, c := range n.Content {
		if (n.Kind != yaml.MappingNode || i%2 == 1) && texts(c) {
			return true
		}
	}
	return false
}

// blank is a copy of a source value with its texts left out: keys with a
// text are absent, texts in lists empty, so that the others keep their place.
func (t *tree) blank(v *yaml.Node) *yaml.Node {
	switch {
	case v.Kind == yaml.MappingNode:
		o := object(v)
		t.merge(o, v)
		return o
	case v.Kind == yaml.SequenceNode && !t.keys:
		o := object(v)
		for _, c := range v.Content {
			o.Content = append(o.Content, t.blank(c))
		}
		return o
	}
	c := clone(v)
	if isText(v) && texts(v) {
		c.Value = ""
	}
	return c
}

// merge adds what is not text (numbers, containers) where dst lacks it.
func (t *tree) merge(dst, src *yaml.Node) {
	for i := 0; i < len(src.Content); i += 2 {
		k, v := src.Content[i].Value, src.Content[i+1]
		if isText(v) || find(src, k) != i {
			continue
		}
		d := child(dst, k)
		switch {
		case d == nil:
			insert(dst, src, k, t.blank(v))
		case isNull(d) && len(v.Content) > 0:
			*d = *t.blank(v)
		default:
			t.mergeInto(d, v)
		}
	}
}

func (t *tree) mergeInto(d, v *yaml.Node) {
	if d.Kind != v.Kind {
		return
	}
	switch {
	case v.Kind == yaml.MappingNode:
		t.merge(d, v)
	case v.Kind == yaml.SequenceNode && len(d.Content) == len(v.Content) && !t.keys:
		for i := range v.Content {
			t.mergeInto(d.Content[i], v.Content[i])
		}
	}
}

func (t *tree) messages() []message {
	var out []message
	var walk func(n *yaml.Node, at []string)
	add := func(v *yaml.Node, at []string, text, hint string) {
		if strings.TrimSpace(text) != "" {
			out = append(out, message{path: at, text: text, hint: hint, ref: v})
		}
	}
	walk = func(n *yaml.Node, at []string) {
		for i, c := range n.Content {
			key, hint := strconv.Itoa(i), c.HeadComment+"\n"+c.LineComment
			if n.Kind == yaml.MappingNode {
				if i%2 == 0 {
					continue
				}
				if key = n.Content[i-1].Value; find(n, key) != i-1 {
					continue
				}
				hint = n.Content[i-1].HeadComment + "\n" + hint
			}
			path := append(slices.Clone(at), key)
			switch {
			case isText(c) && t.keys:
				add(c, path, key, "")
			case isText(c):
				add(c, path, c.Value, comment(hint))
			case c.Kind != yaml.SequenceNode || !t.keys:
				walk(c, path)
			}
		}
	}
	walk(t.src.root, nil)
	return out
}

// comment is a comment as a hint: one line without the signs.
func comment(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "#", " ")), " ")
}

func (t *tree) get(m message) (string, string) {
	d, s := t.root, t.src.root
	for i, k := range m.path {
		at := strings.Join(m.path[:i], " › ")
		if d.Kind != s.Kind {
			return "", fmt.Sprintf("%q: not the same kind of value as in the original", at)
		}
		if s.Kind == yaml.SequenceNode {
			if len(d.Content) != len(s.Content) {
				return "", fmt.Sprintf("%q: the list has %d items, the original %d", at, len(d.Content), len(s.Content))
			}
			if same(d, s) {
				return "", fmt.Sprintf("%q: the list is the same as the original; remove it to have it translated", at)
			}
		}
		if d, s = child(d, k), child(s, k); d == nil || isNull(d) {
			return "", ""
		}
	}
	if !isText(d) {
		return "", fmt.Sprintf("%q: not a text", m.key())
	}
	return d.Value, ""
}

func same(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.Value == b.Value && slices.EqualFunc(a.Content, b.Content, same)
}

// Plain texts that YAML 1.1 readers take for something else.
var notPlain = regexp.MustCompile(`(?i)^(y|n|yes|no|on|off|true|false|null|~|[-+.]?\d.*)$`)

func (t *tree) set(m message, s string) {
	n := text(s)
	if !t.json {
		n.Style = m.ref.(*yaml.Node).Style
		if block := n.Style & (yaml.LiteralStyle | yaml.FoldedStyle); (block != 0 && !strings.Contains(s, "\n")) || (n.Style == 0 && notPlain.MatchString(s)) {
			n.Style = yaml.DoubleQuotedStyle
		}
		n.LineComment = m.ref.(*yaml.Node).LineComment
	}
	d, src := t.root, t.src.root
	for _, k := range m.path[:len(m.path)-1] {
		d, src = child(d, k), child(src, k)
	}
	k := m.path[len(m.path)-1]
	if old := child(d, k); old != nil {
		delete(t.raw, old)
		old.Kind, old.Tag, old.Value, old.Style = n.Kind, n.Tag, n.Value, n.Style
		return
	}
	insert(d, src, k, n)
}

func (t *tree) notes() []string {
	if !t.keys {
		return nil
	}
	var out []string
	var walk func(n *yaml.Node, at []string)
	walk = func(n *yaml.Node, at []string) {
		if n.Kind == yaml.SequenceNode && texts(n) {
			out = append(out, fmt.Sprintf("%q: a list has no keys to translate, copied as it is", strings.Join(at, " › ")))
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i < len(n.Content); i += 2 {
				walk(n.Content[i+1], append(slices.Clone(at), n.Content[i].Value))
			}
		}
	}
	walk(t.src.root, nil)
	return out
}

func (t *tree) encode() ([]byte, error) {
	var b bytes.Buffer
	if t.json {
		t.writeJSON(&b, t.doc, "\n", false)
		b.WriteByte('\n')
		return b.Bytes(), nil
	}
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(len(t.indent))
	if err := errors.Join(enc.Encode(t.doc), enc.Close()); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b.Bytes(), new(yaml.Node)); err != nil {
		return nil, fmt.Errorf("the result would not be valid: %w", err)
	}
	return b.Bytes(), nil
}

var indentRe = regexp.MustCompile(`(?m)^([ \t]+)[^\s#]`)

func indentOf(b []byte) string {
	if m := indentRe.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return "  "
}

// parseYAML returns nil for a file without content.
func parseYAML(f catalogFile) (*tree, error) {
	dec := yaml.NewDecoder(strings.NewReader(f.text()))
	var doc, more yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}
	if isNull(doc.Content[0]) {
		return nil, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("not an object of texts")
	}
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one YAML document in a file is not supported")
	}
	var check func(n *yaml.Node) error
	check = func(n *yaml.Node) error {
		if n.Kind == yaml.AliasNode || n.Anchor != "" {
			return fmt.Errorf("line %d: anchors and aliases are not supported", n.Line)
		}
		for _, c := range n.Content {
			if err := check(c); err != nil {
				return err
			}
		}
		return nil
	}
	if err := check(&doc); err != nil {
		return nil, err
	}
	in := indentOf(f.data)
	if len(in) < 2 || len(in) > 9 {
		in = "  "
	}
	return &tree{doc: &doc, root: doc.Content[0], indent: in}, nil
}

// parseJSON returns nil for a missing file or null.
func parseJSON(f catalogFile) (*tree, error) {
	if f.data == nil {
		return nil, nil
	}
	t := &tree{json: true, indent: indentOf(f.data), raw: map[*yaml.Node]string{}}
	dec := json.NewDecoder(bytes.NewReader(f.data))
	dec.UseNumber()
	var value func() (*yaml.Node, error)
	value = func() (*yaml.Node, error) {
		from := dec.InputOffset()
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		n := &yaml.Node{Kind: yaml.ScalarNode}
		switch v := tok.(type) {
		case string:
			n.Tag, n.Value = "!!str", v
			t.raw[n] = strings.TrimLeft(string(f.data[from:dec.InputOffset()]), " \t\r\n:,")
		case json.Number:
			n.Tag, n.Value = "!!float", v.String()
		case bool:
			n.Tag, n.Value = "!!bool", strconv.FormatBool(v)
		case nil:
			n.Tag, n.Value = "!!null", "null"
		case json.Delim:
			start := dec.InputOffset()
			n.Kind, n.Tag = yaml.SequenceNode, "!!seq"
			if v == '{' {
				n.Kind, n.Tag = yaml.MappingNode, "!!map"
			}
			for dec.More() { // keys come as values of their own
				c, err := value()
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content, c)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if !bytes.Contains(f.data[start:dec.InputOffset()], []byte("\n")) {
				n.Style = yaml.FlowStyle
			}
		}
		return n, nil
	}
	n, err := value()
	if err != nil {
		return nil, fmt.Errorf("not a JSON object of texts: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("something follows the JSON object")
	}
	if isNull(n) {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, errors.New("not a JSON object of texts")
	}
	t.doc, t.root, t.flow = n, n, n.Style == yaml.FlowStyle
	return t, nil
}

// writeJSON writes n; nl is a line break with the indentation of n. What was
// on one line in a file of many lines stays there.
func (t *tree) writeJSON(b *bytes.Buffer, n *yaml.Node, nl string, inline bool) {
	if n.Kind == yaml.ScalarNode {
		if s, ok := t.raw[n]; ok {
			b.WriteString(s)
		} else if isText(n) {
			b.WriteString(quoteJSON(n.Value))
		} else {
			b.WriteString(n.Value)
		}
		return
	}
	brackets, step := "[]", 1
	if n.Kind == yaml.MappingNode {
		brackets, step = "{}", 2
	}
	b.WriteByte(brackets[0])
	inline = inline || (n != t.doc && !t.flow && n.Style == yaml.FlowStyle)
	in := nl + t.indent
	for i := 0; i < len(n.Content); i += step {
		if i > 0 {
			b.WriteByte(',')
		}
		if !inline {
			b.WriteString(in)
		} else if i > 0 {
			b.WriteByte(' ')
		}
		if step == 2 {
			t.writeJSON(b, n.Content[i], in, inline)
			b.WriteString(": ")
		}
		t.writeJSON(b, n.Content[i+step-1], in, inline)
	}
	if len(n.Content) > 0 && !inline {
		b.WriteString(nl)
	}
	b.WriteByte(brackets[1])
}

func quoteJSON(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}
