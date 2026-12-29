package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// fill translates a catalog with a fake AI (tr, default: "PL " before every
// text) and returns the new file. A second run must change nothing.
func fill(t *testing.T, name, src, lang, old string, keys bool, tr func(string) string) (string, Locale, string) {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, name)
	out := localeFile(dir, in, lang)
	_ = os.WriteFile(in, []byte(src), 0o644)
	if old != "" {
		_ = os.WriteFile(out, []byte(old), 0o644)
	}
	if tr == nil {
		tr = func(s string) string { return "PL " + s }
	}
	var prompts strings.Builder
	p := &asker{ask: func(_ int, r provider.Request) (string, error) {
		prompts.WriteString(r.Prompt)
		m := strs(t, r)
		for k, v := range m {
			m[k] = tr(v)
		}
		b, _ := json.Marshal(m)
		return string(b), nil
	}}
	e := newEngine(t, p)
	j := LocalesJob{File: in, Langs: []string{lang}, Out: dir, Keys: keys}
	rep, err := Locales(context.Background(), e, j)
	if err != nil {
		t.Fatalf("%s: %v %+v", name, err, rep)
	}
	got, _ := os.ReadFile(out)
	again, err := Locales(context.Background(), e, j)
	if b, _ := os.ReadFile(out); err != nil || again.Rounds != 0 || string(b) != string(got) {
		t.Errorf("%s: second run: %v %+v\n%s", name, err, again, b)
	}
	return string(got), rep.Locales[0], prompts.String()
}

func equal(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSONOrderAndLists(t *testing.T) {
	src := `{
	"z": "Zed",
	"days": ["Mon", "Tue"],
	"b": "Bee \ud83d\ude00",
	"steps": [{"title": "One", "n": 1}, {"title": "Two", "n": 2}],
	"sizes": [1, 2]
}`
	got, l, _ := fill(t, "en.json", src, "pl", "{\n\t\"mine\": \"\\u017b\",\n\t\"b\": \"B\"\n}", false, nil)
	equal(t, got, `{
	"mine": "\u017b",
	"z": "PL Zed",
	"days": ["PL Mon", "PL Tue"],
	"b": "B",
	"steps": [{"title": "PL One", "n": 1}, {"title": "PL Two", "n": 2}],
	"sizes": [1, 2]
}
`)
	if l.Total != 6 || l.Kept != 1 || l.Added != 5 {
		t.Errorf("%+v", l)
	}
}

func TestJSONListsLeftAlone(t *testing.T) {
	src := `{"same":["Mon","Tue"],"short":["a","b"],"part":["c","d"],"num":"x"}`
	got, l, _ := fill(t, "en.json", src, "pl", `{"same":["Mon","Tue"],"short":["A"],"part":["C",""],"num":7}`, false, nil)
	equal(t, strings.Join(strings.Fields(got), ""), `{"same":["Mon","Tue"],"short":["A"],"part":["C","PLd"],"num":7}`)
	if len(l.Warnings) != 3 || l.Added != 1 {
		t.Errorf("%+v", l)
	}
	_, l, _ = fill(t, "pl.json", `{"Good":"Dobrze","list":["a"]}`, "de", "", true, nil)
	if len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "list has no keys") {
		t.Errorf("%+v", l)
	}
}

// A run that ends early leaves gaps, not the original text.
func TestJSONListGaps(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "en.json")
	_ = os.WriteFile(in, []byte(`{"l":["a","b"]}`), 0o644)
	p := &asker{ask: func(n int, _ provider.Request) (string, error) {
		if n == 1 {
			return `{"1":"A"}`, nil
		}
		return "", os.ErrDeadlineExceeded
	}}
	rep, err := Locales(context.Background(), newEngine(t, p), LocalesJob{File: in, Langs: []string{"pl"}, Out: filepath.Join(dir, "{lang}", "x.json"), Chunk: 1})
	b, _ := os.ReadFile(filepath.Join(dir, "pl", "x.json"))
	if err == nil || rep.Dir != dir || strings.Join(strings.Fields(string(b)), "") != `{"l":["A",""]}` || len(rep.Locales[0].Missing) != 1 {
		t.Errorf("%v %+v %s", err, rep, b)
	}
}

func TestJSONBroken(t *testing.T) {
	for _, s := range []string{``, `[]`, `{"a":"b"} x`, `{"a":`, `{"a" "b"}`} {
		if c, err := parseJSON(catalogFile{data: []byte(s)}); err == nil {
			t.Errorf("%q accepted: %+v", s, c)
		}
	}
}

func TestYAML(t *testing.T) {
	src := `# App
en:
  # shown on the button
  ok: "Fine"
  no_word: Nope
  days: [Mon, Tue]
  max: 3
  long: |
    First.
    Second.
  sub:
    hi: Hello %{name}
`
	got, _, prompt := fill(t, "app.en.yml", src, "pl", "", false, func(s string) string {
		if s == "Nope" {
			return "No"
		}
		return "PL " + s
	})
	equal(t, got, `# App
pl:
  # shown on the button
  ok: "PL Fine"
  no_word: "No"
  days: [PL Mon, PL Tue]
  max: 3
  long: |
    PL First.
    Second.
  sub:
    hi: PL Hello %{name}
`)
	if !strings.Contains(prompt, "shown on the button") {
		t.Error("comment not given to the AI")
	}
	got, l, _ := fill(t, "en.yaml", "a: A\nb: B\nc: 'C'\n", "pl", "# mine\nc: Ce # why\nz: 1\n", false, nil)
	equal(t, got, "a: PL A\nb: PL B\n# mine\nc: Ce # why\nz: 1\n")
	if l.Kept != 1 {
		t.Errorf("%+v", l)
	}
	for _, s := range []string{"a: &x b\nc: *x\n", "a: b\n---\nc: d\n", "- a\n"} {
		if _, err := parseYAML(catalogFile{data: []byte(s)}); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

const pot = `# Demo
#, fuzzy
msgid ""
msgstr ""
"Project-Id-Version: demo\n"
"Content-Type: text/plain; charset=CHARSET\n"

#. a verb
#: main.c:1
msgid "Open"
msgstr ""

msgctxt "menu"
msgid "Open"
msgstr ""

#, c-format
msgid "One file"
msgid_plural "%d files"
msgstr[0] ""
msgstr[1] ""

msgid ""
"Two \"lines\"\n"
"of text\n"
msgstr ""
`

func TestPO(t *testing.T) {
	got, l, prompt := fill(t, "demo.pot", pot, "pl", "", false, nil)
	if l.Total != 6 || !strings.HasSuffix(l.File, "pl.po") {
		t.Errorf("%+v", l)
	}
	for _, want := range []string{
		"Language: pl\\n", "charset=UTF-8", "nplurals=3",
		"#. a verb\n#: main.c:1\nmsgid \"Open\"\nmsgstr \"PL Open\"\n",
		"msgctxt \"menu\"\nmsgid \"Open\"\nmsgstr \"PL Open\"\n",
		"msgstr[0] \"PL One file\"\nmsgstr[1] \"PL %d files\"\nmsgstr[2] \"PL %d files\"\n",
		"msgstr \"\"\n\"PL Two \\\"lines\\\"\\n\"\n\"of text\\n\"\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Contains(got, "fuzzy") || strings.Contains(got, "CHARSET") {
		t.Error("header of the template kept")
	}
	if !strings.Contains(prompt, "numbers such as 2, 3, 22") || !strings.Contains(prompt, "context: menu") {
		t.Error(prompt)
	}
	if t.Failed() {
		t.Log(got)
	}
	if bin, err := exec.LookPath("msgfmt"); err == nil {
		cmd := exec.Command(bin, "-c", "-o", os.DevNull, "-")
		cmd.Stdin = strings.NewReader(got)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("msgfmt: %s", out)
		}
	}
}

func TestPOKeepsEntries(t *testing.T) {
	old := `msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8\n"

# by hand
msgctxt "menu"
msgid "Open"
msgstr ""
"Otw"
"órz"

#, fuzzy, c-format
#| msgid "A file"
msgid "One file"
msgid_plural "%d files"
msgstr[0] ""
msgstr[1] ""

#, fuzzy
msgid "Two \"lines\"\nof text\n"
msgstr "Dwie\nlinie\n"

#~ msgid "gone"
#~ msgstr "nie ma"
`
	got, l, _ := fill(t, "demo.pot", pot, "pl", old, false, nil)
	head := `"Plural-Forms: nplurals=3; plural=(n==1 ? 0 : n%10>=2 && n%10<=4 && (n%100<10 || n%100>=20) ? 1 : 2);\n"`
	want := strings.Replace(old, `msgstr "Content-Type: text/plain; charset=UTF-8\n"`,
		"msgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n"+head+"\n\n#. a verb\n#: main.c:1\nmsgid \"Open\"\nmsgstr \"PL Open\"", 1)
	want = strings.Replace(want, "#, fuzzy, c-format\n#| msgid \"A file\"\n", "#, c-format\n", 1)
	want = strings.Replace(want, "msgstr[0] \"\"\nmsgstr[1] \"\"\n", "msgstr[0] \"PL One file\"\nmsgstr[1] \"PL %d files\"\nmsgstr[2] \"PL %d files\"\n", 1)
	equal(t, got, want)
	if l.Kept != 2 || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "fuzzy") {
		t.Errorf("%+v", l)
	}
	_, l, _ = fill(t, "demo.pot", pot, "eo", "", false, nil)
	if l.Total != 3 || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "Plural-Forms") {
		t.Errorf("unknown plural rule: %+v", l)
	}
	for _, s := range []string{"msgid \"a\"\n", "msgstr \"a\"\n", "\"a\"\n", "nonsense\n", "msgid \"a\"\nmsgstr \"\"\n\nmsgid \"a\"\nmsgstr \"\"\n",
		"msgid \"\"\nmsgstr \"Content-Type: text/plain; charset=ISO-8859-2\\n\"\n"} {
		if _, err := parsePO(catalogFile{data: []byte(s)}); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestPOLongComment(t *testing.T) {
	src := "#. " + strings.Repeat("words ", 100) + "\nmsgctxt \"box\"\nmsgid \"One\"\nmsgid_plural \"%d\"\nmsgstr[0] \"\"\n"
	_, _, prompt := fill(t, "a.pot", src, "pl", "", false, nil)
	for _, want := range []string{"such as 1; context: box", "such as 2, 3, 22; context", "such as 0, 5, 21; context"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	m := message{text: "x", hint: strings.Repeat("h", 1000)}
	if n := len(chunks([]message{m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m, m}, 0)); n != 2 {
		t.Errorf("%d chunks: hints not counted", n)
	}
}

const ftl = `### Demo

## Menu

-brand = Demo
# the title
title = About { -brand }
    .tooltip = More about it
emails = { $n ->
        [one] One mail
       *[other] { NUMBER($n) } mails, "quoted
    }
text =
    First line

    Second line
`

func TestFluent(t *testing.T) {
	tr := func(s string) string {
		s = strings.Replace(s, "mails", "listów", 1)
		if strings.HasPrefix(s, "{") {
			return s
		}
		return "PL " + s
	}
	got, l, prompt := fill(t, "en.ftl", ftl, "pl", "", false, tr)
	equal(t, got, `### Demo

## Menu

-brand = PL Demo
# the title
title = PL About { -brand }
    .tooltip = PL More about it
emails =
    { $n ->
        [one] One mail
       *[other] { NUMBER($n) } listów, "quoted
    }
text =
    PL First line

    Second line
`)
	if l.Total != 5 || !strings.Contains(prompt, "the title") || !strings.Contains(prompt, "Fluent") {
		t.Errorf("%+v", l)
	}
	got, _, _ = fill(t, "en.ftl", "a = A\nb = B\n    .x = X\nc = C\n", "pl", "# mine\nb =   Be\n\nz = Zet\n", false, nil)
	equal(t, got, "a = PL A\n# mine\nb =   Be\n    .x = PL X\nc = PL C\n\nz = Zet\n")
	for _, s := range []string{"a = { $x\n", "a = }\n", "nonsense\n", "a = b\na = c\n", "a = { $n ->\n    [one] x\n    }\n"} {
		if _, err := parseFluent(catalogFile{data: []byte(s)}); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestBadFluent(t *testing.T) {
	sel := "{ $n ->\n    [one] a\n   *[other] b\n}"
	for _, c := range []struct {
		s, t string
		ok   bool
	}{
		{"Hi { $a } from { -b }", "Od { -b(case: \"gen\") } dla {$a}", true},
		{"Hi { $a }", "Cześć { $b }", false},
		{"Hi { $a }", "Cześć { $a", false},
		{sel, "{ $n ->\n    [one] x\n    [few] y\n   *[many] z\n}", true},
		{sel, "{ $n -> [one] x *[other] y }", false},
		{sel, "{ $n ->\n    [one] x\n    [other] y\n}", false},
		{sel, "{ $n ->\n    [one] x\n   *[other] y }", false},
		{"a\nb", "a\n.b = c", false},
	} {
		if got := badFluent(c.s, c.t); (got == "") != c.ok {
			t.Errorf("%q → %q: %q", c.s, c.t, got)
		}
	}
}

func TestUnknownCatalog(t *testing.T) {
	if _, err := Locales(context.Background(), newEngine(t, &asker{}), LocalesJob{File: "x.ini", Langs: []string{"pl"}}); err == nil || !strings.Contains(err.Error(), "ftl") {
		t.Error(err)
	}
}

// What a YAML file has stays as it is written; only the missing is added.
func TestYAMLKeepsLayout(t *testing.T) {
	for _, c := range []struct{ name, file, src, old, want string }{
		{"sections and lists", "en.yml",
			"en:\n  first: F\n  a:\n    x: X\n    y: Y\n    z: Z\n  days:\n  - Mon\n  - Tue\n  b:\n    q: Q\n  c: C\n  d: D\n",
			"# Mój plik\n\npl:\n\n  # o a\n  a:\n    y:   'Żółw'   # tak\n\n  days:\n  - Pon\n  - ''\n\n  # o b\n  b:\n    q: \"Ku\"\n\n\n# koniec\n",
			"# Mój plik\n\npl:\n\n  first: PL F\n  # o a\n  a:\n    x: PL X\n    y:   'Żółw'   # tak\n    z: PL Z\n\n  days:\n  - Pon\n  - PL Tue\n\n  # o b\n  b:\n    q: \"Ku\"\n  c: PL C\n  d: PL D\n\n\n# koniec\n"},
		{"empty values", "en.yaml",
			"a: A\nb: B\nc: \"C\"\nd: |\n  D\n  E\ne:\n  f: F\n  g:\n    - h: H\nz: Z\n",
			"a:\nb: ~  # be\n\nc: \"\"\nd: '' # de\n\ne: # e\n\nz: Zet",
			"a: PL A\nb: PL B  # be\n\nc: \"PL C\"\nd: | # de\n  PL D\n  E\n\ne: # e\n  f: PL F\n  g:\n    - h: PL H\n\nz: Zet\n"},
		{"flow", "en.yaml",
			"l: [a, b]\nm: {x: X, y: Y}\nn: N\n",
			"l: ['ą, ]', \"\"]   # el\n\nm: { x: don't } # em\n\nn:  En\n",
			"l: ['ą, ]', PL b]   # el\n\nm: {x: don't, y: PL Y} # em\n\nn:  En\n"},
		{"lists of objects", "en.yaml",
			"s:\n  - t: T\n    u: U\n    n: 1\n  - t: V\n    u: W\n",
			"s:\n- u: Uu\n\n- t: Vau\n  # last\n",
			"s:\n- t: PL T\n  u: Uu\n  n: 1\n\n- t: Vau\n  u: PL W\n  # last\n"},
		{"blocks", "en.yaml",
			"a: A\nb: B\nc:\n  d: D\n  e: E\nf: F\n",
			"a: |\n  Raz\n\n  # nie komentarz\n\nc:\n  d: >-\n    Dwa\n    # też nie\n\n# o f\nf: Ef\n",
			"a: |\n  Raz\n\n  # nie komentarz\nb: PL B\n\nc:\n  d: >-\n    Dwa\n    # też nie\n  e: PL E\n\n# o f\nf: Ef\n"},
		{"no language yet", "en.yml", "en:\n  a: A\n", "de:\n\n    a: Ah\n", "de:\n\n    a: Ah\npl:\n    a: PL A\n"},
		{"windows", "en.yaml", "a: A\nb: B\n", "a: Ah\r\n\r\n# x\r\n", "a: Ah\r\nb: PL B\r\n\r\n# x\r\n"},
		{"complete", "en.yaml", "a: A\nl: [x]\n", "l:   [ 'X' ]\n\n\na:   Ah", "l:   [ 'X' ]\n\n\na:   Ah"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, _ := fill(t, c.file, c.src, "pl", c.old, false, nil)
			equal(t, got, c.want)
		})
	}
}

// What cannot be changed in place is written anew, and still right.
func TestYAMLFallback(t *testing.T) {
	got, _, _ := fill(t, "en.yaml", "a: A\nb: B\n", "pl", "a: \"x\n\n# y\"\n", false, nil)
	equal(t, got, "a: \"x\\n# y\"\nb: PL B\n")
}
