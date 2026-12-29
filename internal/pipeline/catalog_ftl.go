package pipeline

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// fluent is a Fluent (FTL) catalog. As in po, everything but new
// translations keeps its lines.
type fluent struct {
	items []*ftlItem
	byID  map[string]*ftlItem
	src   *fluent
}

// ftlItem is a message or term, or a line between them.
type ftlItem struct {
	id    string   // empty: a line
	head  []string // comment that belongs to the message, or the line
	parts []*ftlPart
}

// ftlPart is the value of a message or one of its attributes.
type ftlPart struct {
	name  string // attribute; empty: the value
	lines []string
	text  string
}

func (it *ftlItem) part(name string) *ftlPart {
	for _, p := range it.parts {
		if p.name == name {
			return p
		}
	}
	return nil
}

var (
	ftlEntry = regexp.MustCompile(`^(-?[A-Za-z][\w-]*) *= *(.*)$`)
	ftlAttr  = regexp.MustCompile(`^ +\.([A-Za-z][\w-]*) *= *(.*)$`)
	ftlRef   = regexp.MustCompile(`[$-]?[A-Za-z][\w-]*(\.[A-Za-z][\w-]*)?\s*:?`)
)

// ftlScan follows the braces of a pattern line by line.
type ftlScan struct {
	open     []byte // 'e': in an expression, 'v': in the variants of a selection
	expr     strings.Builder
	defaults int
	selects  int
	arrow    bool // the last line opened a selection
}

func (s *ftlScan) line(l string) error {
	top := func() byte {
		if len(s.open) == 0 {
			return 0
		}
		return s.open[len(s.open)-1]
	}
	begin := strings.TrimSpace(l)
	if begin == "" {
		return nil
	}
	if s.arrow && begin[0] != '[' && !strings.HasPrefix(begin, "*[") {
		return errors.New("after -> the next line must be a [key]")
	}
	s.arrow = false
	if top() == 'v' && strings.HasPrefix(begin, "*[") {
		s.defaults++
	}
	for i := 0; i < len(l); i++ {
		switch c := l[i]; {
		case c == '{':
			s.open = append(s.open, 'e')
			s.expr.WriteByte('\n')
		case c == '}' && top() == 0:
			return errors.New("a } without {")
		case c == '}':
			if top() == 'v' && strings.TrimSpace(l[:i]) != "" {
				return errors.New("the } that ends a selection must begin a line")
			}
			s.open = s.open[:len(s.open)-1]
			s.expr.WriteByte('\n')
		case top() != 'e':
		case c == '"':
			end := i + 1
			for end < len(l) && l[end] != '"' {
				if l[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(l) {
				return errors.New("a string in { } is not closed")
			}
			i = end
		case c == '-' && strings.HasPrefix(l[i:], "->"):
			if strings.TrimSpace(l[i+2:]) != "" {
				return errors.New("nothing may follow -> on its line")
			}
			s.open[len(s.open)-1] = 'v'
			s.selects++
			s.arrow = true
			s.expr.WriteByte('\n')
			return nil
		default:
			s.expr.WriteByte(c)
		}
	}
	return nil
}

func (s *ftlScan) end() error {
	if len(s.open) > 0 {
		return errors.New("a { is not closed")
	}
	if s.defaults != s.selects {
		return errors.New("every selection needs exactly one *[default]")
	}
	return nil
}

// refs are the names used in expressions, without those of arguments.
func (s *ftlScan) refs() []string {
	var out []string
	for _, r := range ftlRef.FindAllString(s.expr.String(), -1) {
		if !strings.HasSuffix(r, ":") {
			out = append(out, strings.TrimSpace(r))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func scanFluent(text string) (*ftlScan, error) {
	s := &ftlScan{}
	for _, l := range strings.Split(text, "\n") {
		if len(s.open) == 0 && strings.Contains(text, "\n") {
			if t := strings.TrimSpace(l); t != "" && strings.ContainsRune("[*.", rune(t[0])) {
				return s, fmt.Errorf("a line of text must not begin with %c", t[0])
			}
		}
		if err := s.line(l); err != nil {
			return s, err
		}
	}
	return s, s.end()
}

// badFluent is badTranslation for patterns.
func badFluent(s, t string) string {
	want, _ := scanFluent(s) // the parser accepted it
	have, err := scanFluent(t)
	if err != nil {
		return err.Error()
	}
	if a, b := want.refs(), have.refs(); !slices.Equal(a, b) {
		return fmt.Sprintf("the names used in { } must be [%s], not [%s]", strings.Join(a, " "), strings.Join(b, " "))
	}
	return ""
}

func parseFluent(f catalogFile) (*fluent, error) {
	c := &fluent{byID: map[string]*ftlItem{}}
	var cur *ftlItem
	var part *ftlPart
	var scan *ftlScan
	var first string
	var held []string // comment or empty lines not placed yet
	flush := func() {
		for _, l := range held {
			c.items = append(c.items, &ftlItem{head: []string{l}})
		}
		held = nil
	}
	finish := func(line int) error {
		if part == nil {
			return nil
		}
		if err := scan.end(); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		part.text = pattern(first, part.lines[1:])
		part = nil
		return nil
	}
	start := func(name, l, value string) error {
		part, scan, first = &ftlPart{name: name, lines: []string{l}}, &ftlScan{}, value
		cur.parts = append(cur.parts, part)
		return scan.line(value)
	}
	for i, l := range strings.Split(strings.TrimSuffix(f.text(), "\n"), "\n") {
		var err error
		inside := part != nil && len(scan.open) > 0
		attr := ftlAttr.FindStringSubmatch(l)
		entry := ftlEntry.FindStringSubmatch(l)
		switch {
		case strings.TrimSpace(l) == "":
			held = append(held, l)
		case !inside && cur != nil && part != nil && attr != nil:
			if err = finish(i + 1); err == nil {
				cur.parts[len(cur.parts)-1].lines = append(cur.parts[len(cur.parts)-1].lines, held...)
				held = nil
				err = start(attr[1], l, attr[2])
			}
		case part != nil && (inside || l[0] == ' '):
			part.lines = append(append(part.lines, held...), l)
			held = nil
			err = scan.line(l)
		case l[0] == '#':
			if err = finish(i + 1); err == nil {
				held = append(held, l)
			}
		case entry != nil:
			if err = finish(i + 1); err != nil {
				break
			}
			cur = &ftlItem{id: entry[1]}
			for n := len(held); n > 0 && (held[n-1] == "#" || strings.HasPrefix(held[n-1], "# ")); n-- {
				cur.head = append([]string{held[n-1]}, cur.head...)
				held = held[:n-1]
			}
			flush()
			if c.byID[cur.id] != nil {
				return nil, fmt.Errorf("line %d: %s is there twice", i+1, cur.id)
			}
			c.items, c.byID[cur.id] = append(c.items, cur), cur
			err = start("", l, entry[2])
		default:
			err = errors.New("not Fluent syntax")
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	if err := finish(strings.Count(f.text(), "\n") + 1); err != nil {
		return nil, err
	}
	flush()
	return c, nil
}

// pattern is a value without the indentation of the file.
func pattern(first string, rest []string) string {
	indent := -1
	for _, l := range rest {
		if t := strings.TrimLeft(l, " "); t != "" && (indent < 0 || len(l)-len(t) < indent) {
			indent = len(l) - len(t)
		}
	}
	out := []string{first}
	for _, l := range rest {
		out = append(out, strings.TrimRight(l[min(len(l), max(0, indent)):], " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func openFluent(srcFile, old catalogFile, _ string, _ bool) (catalog, error) {
	src, err := parseFluent(srcFile)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", srcFile.path, err)
	}
	c, err := parseFluent(old)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", old.path, err)
	}
	if len(c.byID) == 0 { // the same layout, to be filled
		c.items = nil
		for _, it := range src.items {
			n := &ftlItem{id: it.id, head: it.head}
			c.items = append(c.items, n)
			if n.id != "" {
				c.byID[n.id] = n
			}
		}
	}
	c.src = src
	return c, nil
}

type ftlAt struct {
	item *ftlItem
	part *ftlPart
}

func (c *fluent) messages() []message {
	var out []message
	for _, it := range c.src.items {
		for _, p := range it.parts {
			if p.text == "" {
				continue
			}
			path := []string{it.id}
			if p.name != "" {
				path = append(path, "."+p.name)
			}
			out = append(out, message{path, p.text, comment(strings.Join(it.head, " ")), ftlAt{it, p}})
		}
	}
	return out
}

func (c *fluent) get(m message) (string, string) {
	at := m.ref.(ftlAt)
	if it := c.byID[at.item.id]; it != nil {
		if p := it.part(at.part.name); p != nil {
			return p.text, ""
		}
	}
	return "", ""
}

func (c *fluent) set(m message, s string) {
	at := m.ref.(ftlAt)
	it := c.byID[at.item.id]
	if it == nil {
		it = &ftlItem{id: at.item.id, head: at.item.head}
		src := c.src.items
		i := spot(slices.Index(src, at.item), len(src), len(c.items), func(i int) int {
			if d := c.byID[src[i].id]; d != nil {
				return slices.Index(c.items, d)
			}
			return -1
		})
		c.items = slices.Insert(c.items, i, it)
		c.byID[it.id] = it
	}
	p := it.part(at.part.name)
	if p == nil {
		p = &ftlPart{name: at.part.name}
		if p.name == "" {
			it.parts = slices.Insert(it.parts, 0, p)
		} else {
			it.parts = append(it.parts, p)
		}
	}
	p.text = s
	start, in := it.id+" =", "    "
	if p.name != "" {
		start, in = "    ."+p.name+" =", "        "
	}
	if !strings.Contains(s, "\n") {
		p.lines = []string{start + " " + s}
		return
	}
	p.lines = []string{start}
	for _, l := range strings.Split(s, "\n") {
		p.lines = append(p.lines, strings.TrimRight(in+strings.ReplaceAll(l, "\t", "    "), " "))
	}
}

func (c *fluent) notes() []string { return nil }

func (c *fluent) encode() ([]byte, error) {
	var out []string
	for _, it := range c.items {
		switch {
		case it.id == "":
			out = append(out, it.head...)
			continue
		case len(it.parts) == 0, it.id[0] == '-' && it.part("") == nil:
			continue // nothing yet; a term must have a value
		}
		out = append(out, it.head...)
		if it.part("") == nil {
			out = append(out, it.id+" =")
		}
		for _, p := range it.parts {
			out = append(out, p.lines...)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}
