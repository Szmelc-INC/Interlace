package pipeline

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// po is a gettext catalog. Entries keep their lines; only the msgstr of
// those that get a translation is written anew.
type po struct {
	entries []*poEntry
	byKey   map[string]*poEntry
	src     *po
	forms   []string // for which numbers the target language uses each plural form
	lang    string
}

type poEntry struct {
	head []string // empty lines and comments before the entry
	ids  []string // lines of msgctxt, msgid, msgid_plural; none: only comments
	strs []string // lines of msgstr

	ctx, id, plural string
	hasCtx, many    bool // many: there is a msgid_plural
	str             map[int]string
	dirty           bool // str changed, strs did not
}

func (e *poEntry) key() string {
	if e.hasCtx {
		return e.ctx + "\x04" + e.id
	}
	return e.id
}

var (
	poLine    = regexp.MustCompile(`^(?:(msgctxt|msgid_plural|msgid|msgstr)(?:\[(\d+)\])?[ \t]*)?(".*")$`)
	fuzzyRe   = regexp.MustCompile(`^#,.*\bfuzzy\b`)
	charsetRe = regexp.MustCompile(`(?i)charset=([\w-]+)`)
	npluralRe = regexp.MustCompile(`nplurals\s*=\s*(\d+)`)
)

// parsePO returns nil for a missing or empty file.
func parsePO(f catalogFile) (*po, error) {
	if strings.TrimSpace(string(f.data)) == "" {
		return nil, nil
	}
	p := &po{byKey: map[string]*poEntry{}}
	cur := &poEntry{str: map[int]string{}}
	var field *string // continued by lines that are only a string
	form := -1
	flush := func() error {
		if len(cur.ids) > 0 {
			if len(cur.strs) == 0 {
				return fmt.Errorf("msgid %q has no msgstr", cur.id)
			}
			if _, ok := p.byKey[cur.key()]; ok {
				return fmt.Errorf("msgid %q is there twice", cur.id)
			}
			p.byKey[cur.key()] = cur
		}
		if len(cur.ids)+len(cur.head) > 0 {
			p.entries = append(p.entries, cur)
		}
		cur, field, form = &poEntry{str: map[int]string{}}, nil, -1
		return nil
	}
	for i, l := range strings.Split(strings.TrimSuffix(f.text(), "\n"), "\n") {
		s := strings.TrimSpace(l)
		if s == "" || s[0] == '#' {
			obsolete := len(cur.head) > 0 && strings.HasPrefix(cur.head[len(cur.head)-1], "#~")
			if len(cur.strs) > 0 || (s == "" && obsolete) {
				if err := flush(); err != nil {
					return nil, err
				}
			}
			if len(cur.ids) > 0 {
				return nil, fmt.Errorf("line %d: a comment or empty line inside an entry", i+1)
			}
			cur.head = append(cur.head, l)
			continue
		}
		m := poLine.FindStringSubmatch(s)
		if m == nil {
			return nil, fmt.Errorf("line %d: not a line of a .po file", i+1)
		}
		v, err := strconv.Unquote(m[3])
		if err != nil {
			return nil, fmt.Errorf("line %d: bad string", i+1)
		}
		if (m[1] == "msgctxt" || m[1] == "msgid") && len(cur.strs) > 0 {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		switch m[1] {
		case "msgctxt":
			field, cur.hasCtx = &cur.ctx, true
		case "msgid":
			field = &cur.id
		case "msgid_plural":
			field, cur.many = &cur.plural, true
		case "msgstr":
			field, form = nil, 0
			if m[2] != "" {
				form, _ = strconv.Atoi(m[2])
			}
		}
		if m[1] != "msgstr" && len(cur.strs) == 0 {
			if field == nil {
				return nil, fmt.Errorf("line %d: a string without msgid", i+1)
			}
			*field += v
			cur.ids = append(cur.ids, l)
			continue
		}
		if len(cur.ids) == 0 {
			return nil, fmt.Errorf("line %d: msgstr without msgid", i+1)
		}
		cur.str[form] += v
		cur.strs = append(cur.strs, l)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if h := p.byKey[""]; h != nil {
		if m := charsetRe.FindStringSubmatch(h.str[0]); m != nil && !slices.Contains([]string{"utf-8", "utf8", "us-ascii", "ascii", "charset"}, strings.ToLower(m[1])) {
			return nil, fmt.Errorf("the charset is %s, only UTF-8 is supported", m[1])
		}
	}
	return p, nil
}

func openPO(srcFile, old catalogFile, lang string, _ bool) (catalog, error) {
	src, err := parsePO(srcFile)
	if err == nil && src == nil {
		err = errors.New("empty")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", srcFile.path, err)
	}
	p, err := parsePO(old)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", old.path, err)
	}
	if p == nil {
		p = &po{byKey: map[string]*poEntry{}}
	}
	p.src, p.lang = src, lang
	p.header(lang)
	return p, nil
}

// header makes sure there is one, and finds the plural forms.
func (p *po) header(lang string) {
	h := p.byKey[""]
	if h == nil {
		h = &poEntry{ids: []string{`msgid ""`}, str: map[int]string{}, dirty: true}
		if s := p.src.byKey[""]; s != nil {
			h.str[0] = s.str[0]
			for _, l := range s.head {
				if !fuzzyRe.MatchString(l) {
					h.head = append(h.head, l)
				}
			}
		}
		// Those of the source are about another language.
		for _, k := range []string{"Last-Translator", "Language-Team", "Plural-Forms", "PO-Revision-Date"} {
			h.setField(k, "")
		}
		h.setField("Language", strings.ReplaceAll(lang, "-", "_"))
		h.setField("MIME-Version", "1.0")
		h.setField("Content-Type", "text/plain; charset=UTF-8")
		h.setField("Content-Transfer-Encoding", "8bit")
		p.entries = slices.Insert(p.entries, 0, h)
		p.byKey[""] = h
	}
	rule, examples := pluralForms(lang)
	if m := npluralRe.FindStringSubmatch(h.str[0]); m != nil {
		// The header wins; without the numbers the forms are only counted.
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > 9 {
			return
		}
		if p.forms = examples; n != len(examples) {
			p.forms = make([]string, n)
		}
	} else if rule != "" && slices.ContainsFunc(p.src.entries, func(e *poEntry) bool { return e.many }) {
		h.setField("Plural-Forms", rule)
		h.dirty = true
		p.forms = examples
	}
}

// setField changes a line of the header; "" removes it.
func (e *poEntry) setField(name, value string) {
	var out []string
	done := value == ""
	for _, l := range strings.Split(strings.TrimSuffix(e.str[0], "\n"), "\n") {
		if k, _, _ := strings.Cut(l, ":"); strings.EqualFold(k, name) {
			if done {
				continue
			}
			l, done = name+": "+value, true
		}
		if l != "" {
			out = append(out, l)
		}
	}
	if !done {
		out = append(out, name+": "+value)
	}
	e.str[0] = strings.Join(out, "\n") + "\n"
}

// pluralForms are gettext's rules (msginit) for a language, and numbers that
// take each form. Unknown languages have none.
func pluralForms(lang string) (string, []string) {
	base, _, _ := strings.Cut(strings.ReplaceAll(lang, "_", "-"), "-")
	if strings.EqualFold(strings.ReplaceAll(lang, "_", "-"), "pt-BR") {
		base = "fr"
	}
	const slavic = "nplurals=3; plural=(n%10==1 && n%100!=11 ? 0 : n%10>=2 && n%10<=4 && (n%100<10 || n%100>=20) ? 1 : 2);"
	switch base {
	case "ja", "ko", "zh", "vi":
		return "nplurals=1; plural=0;", []string{"0, 1, 2, 5"}
	case "bg", "da", "de", "el", "en", "es", "fi", "he", "hu", "it", "nb", "nl", "pt", "sv", "tr":
		return "nplurals=2; plural=(n != 1);", []string{"1", "0, 2, 5"}
	case "fr":
		return "nplurals=2; plural=(n > 1);", []string{"0, 1", "2, 5"}
	case "cs", "sk":
		return "nplurals=3; plural=(n==1) ? 0 : (n>=2 && n<=4) ? 1 : 2;", []string{"1", "2, 3, 4", "0, 5, 21"}
	case "pl":
		return "nplurals=3; plural=(n==1 ? 0 : n%10>=2 && n%10<=4 && (n%100<10 || n%100>=20) ? 1 : 2);", []string{"1", "2, 3, 22", "0, 5, 21"}
	case "hr", "ru", "sr", "uk":
		return slavic, []string{"1, 21, 31", "2, 3, 22", "0, 5, 11"}
	}
	return "", nil
}

type poRef struct {
	src  *poEntry
	form int // -1: no plural
}

func (p *po) messages() []message {
	var out []message
	for _, e := range p.src.entries {
		if len(e.ids) == 0 || e.key() == "" || strings.TrimSpace(e.id) == "" {
			continue
		}
		var hints, path []string
		for _, l := range e.head {
			if c, ok := strings.CutPrefix(l, "#."); ok {
				hints = append(hints, strings.TrimSpace(c))
			}
		}
		if e.hasCtx {
			// Long comments are cut, so what matters most comes first.
			hints, path = append([]string{"context: " + e.ctx}, hints...), append(path, e.ctx)
		}
		path = append(path, e.id)
		if !e.many {
			out = append(out, message{path, e.id, strings.Join(hints, "; "), poRef{e, -1}})
			continue
		}
		for i, numbers := range p.forms {
			// The singular may lack the number, so it can only stand for
			// a form that is for 1 alone.
			text, hint := e.plural, fmt.Sprintf("plural form %d of %d", i+1, len(p.forms))
			if numbers == "1" {
				text = e.id
			}
			if numbers != "" {
				hint = "the plural form for numbers such as " + numbers
			}
			out = append(out, message{append(slices.Clone(path), "["+strconv.Itoa(i)+"]"), text,
				strings.Join(append([]string{hint}, hints...), "; "), poRef{e, i}})
		}
	}
	return out
}

func (p *po) get(m message) (string, string) {
	r := m.ref.(poRef)
	e := p.byKey[r.src.key()]
	if e == nil {
		return "", ""
	}
	if e.many != r.src.many {
		return "", fmt.Sprintf("%q: only one of the catalogs has plural forms for it", e.id)
	}
	s := e.str[max(0, r.form)]
	if strings.TrimSpace(s) != "" && slices.ContainsFunc(e.head, fuzzyRe.MatchString) {
		return s, fmt.Sprintf("%q: marked fuzzy", e.id)
	}
	return s, ""
}

func (p *po) set(m message, s string) {
	r := m.ref.(poRef)
	e := p.byKey[r.src.key()]
	if e == nil {
		c := *r.src
		c.head, c.strs, c.str = []string{""}, nil, map[int]string{}
		for _, l := range r.src.head {
			if strings.HasPrefix(l, "#.") || strings.HasPrefix(l, "#:") || strings.HasPrefix(l, "#,") {
				c.head = append(c.head, l)
			}
		}
		e = &c
		src := p.src.entries
		at := spot(slices.Index(src, r.src), len(src), len(p.entries), func(i int) int {
			if d := p.byKey[src[i].key()]; d != nil && len(src[i].ids) > 0 {
				return slices.Index(p.entries, d)
			}
			return -1
		})
		p.entries = slices.Insert(p.entries, at, e)
		p.byKey[e.key()] = e
	}
	if !slices.ContainsFunc(sortedForms(e.str), func(i int) bool { return strings.TrimSpace(e.str[i]) != "" }) {
		e.head = unfuzzy(e.head)
	}
	e.str[max(0, r.form)] = s
	e.dirty = true
}

func sortedForms(m map[int]string) []int {
	var out []int
	for i := range m {
		out = append(out, i)
	}
	slices.Sort(out)
	return out
}

// unfuzzy removes the flag, and the old msgid it is about.
func unfuzzy(head []string) []string {
	if !slices.ContainsFunc(head, fuzzyRe.MatchString) {
		return head
	}
	var out []string
	for _, l := range head {
		if strings.HasPrefix(l, "#|") {
			continue
		}
		if strings.HasPrefix(l, "#,") {
			var flags []string
			for _, f := range strings.Split(l[2:], ",") {
				if f = strings.TrimSpace(f); f != "" && f != "fuzzy" {
					flags = append(flags, f)
				}
			}
			if len(flags) == 0 {
				continue
			}
			l = "#, " + strings.Join(flags, ", ")
		}
		out = append(out, l)
	}
	return out
}

func (p *po) notes() []string {
	n := 0
	for _, e := range p.src.entries {
		if e.many {
			n++
		}
	}
	if n == 0 || len(p.forms) > 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d messages with plural forms left out: the rule for %s is not known; put a Plural-Forms line into the header of the file", n, p.lang)}
}

func (p *po) encode() ([]byte, error) {
	var out []string
	for _, e := range p.entries {
		out = append(append(out, e.head...), e.ids...)
		switch {
		case !e.dirty:
			out = append(out, e.strs...)
		case !e.many:
			out = append(out, quotePO("msgstr", e.str[0])...)
		default:
			n := len(p.forms)
			if have := sortedForms(e.str); len(have) > 0 {
				n = max(n, have[len(have)-1]+1)
			}
			for i := range n {
				out = append(out, quotePO(fmt.Sprintf("msgstr[%d]", i), e.str[i])...)
			}
		}
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}

var poEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

// quotePO writes a string, one line of the file per line of text.
func quotePO(word, s string) []string {
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) < 2 {
		return []string{word + ` "` + poEscape.Replace(s) + `"`}
	}
	out := []string{word + ` ""`}
	for _, l := range parts {
		out = append(out, `"`+poEscape.Replace(l)+`"`)
	}
	return out
}
