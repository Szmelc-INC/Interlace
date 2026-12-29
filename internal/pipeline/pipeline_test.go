package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

var good = map[string]string{
	"man":   ".TH DEMO 1\n.SH NAME\ndemo \\- shows things\n.SH SYNOPSIS\n.B demo\n[\\-\\-all]\n.SH DESCRIPTION\nIt shows.\n",
	"tldr":  "# demo\n\n> Shows things.\n\n- One:\n\n`demo`\n\n- Two:\n\n`demo --all`\n\n- Three:\n\n`demo {{file}}`\n",
	"cheat": "# a\ndemo\n\n# b\ndemo b\n\n# c\ndemo c\n\n# d\ndemo d\n\n# e\ndemo --all\n",
	"wtf":   "API\tapplication programming interface\nCLI\tcommand line interface\n",
	"wiki":  "# Demo\n\n" + strings.Repeat("Words about the demo. ", 60) + "\n\n## A\n\n## B\n\n## C\n\n## D\n",
}

func newEngine(t *testing.T, p provider.Provider) *engine.Engine {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("INTERLACE_OFFLINE", "1")
	c := config.Default()
	c.Provider = "dry"
	e, err := engine.New(c, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.Provider = p
	return e
}

func project(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("# demo\n\nShows things. `demo --all` shows all.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

type asker struct {
	n   int
	ask func(n int, r provider.Request) (string, error)
}

func (a *asker) Name() string { return "fake" }
func (a *asker) Drivers(context.Context) ([]provider.Driver, error) {
	return nil, nil
}
func (a *asker) Ask(_ context.Context, r provider.Request) (provider.Answer, error) {
	a.n++
	s, err := a.ask(a.n, r)
	return provider.Answer{Text: s}, err
}

type agent struct {
	asker
	specs []provider.AgentSpec
	work  func(n int, s provider.AgentSpec) error
}

func (a *agent) RunAgent(_ context.Context, s provider.AgentSpec, _ provider.OnEvent) (provider.Answer, error) {
	a.specs = append(a.specs, s)
	return provider.Answer{Text: "done"}, a.work(len(a.specs), s)
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "out", name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChecks(t *testing.T) {
	for _, f := range Formats {
		if bad := f.Check(good[f.ID]); len(bad) > 0 {
			t.Errorf("%s: good page refused: %v", f.ID, bad)
		}
		if bad := f.Check("Sure, here is the page you wanted.\n"); len(bad) == 0 {
			t.Errorf("%s: prose accepted", f.ID)
		}
	}
	for _, req := range []string{".so /etc/passwd", ".sy id", "' pso id"} {
		if bad := checkMan(good["man"] + req + "\n"); len(bad) == 0 || !strings.Contains(bad[0], "forbidden") {
			t.Errorf("%q accepted: %v", req, bad)
		}
	}
	if len(checkMan(strings.Replace(good["man"], "DEMO", "NAME", 1))) == 0 {
		t.Error("template name accepted")
	}
	if got := strings.Join(flags(`\fB\-\-all\fR, --no-x=1 a--b --all`), " "); got != "--all --no-x" {
		t.Errorf("flags: %s", got)
	}
}

func TestExplain(t *testing.T) {
	got := explain("troff:<standard input>:2: warning: name '..' not defined", []string{".B x", `\.\.\.`})
	if !strings.Contains(got, "line 2 `\\.\\.\\.`") || !strings.Contains(got, `put \& before it`) {
		t.Error(got)
	}
}

func TestUnfence(t *testing.T) {
	for in, want := range map[string]string{
		"```md\n# T\n```":                    "# T\n",
		"```md\n# T\n```sh\nx\n```\n```":     "# T\n```sh\nx\n```\n",
		"```sh\na\n```\ntext\n```sh\nb\n```": "```sh\na\n```\ntext\n```sh\nb\n```",
		"# T\n```sh\nx\n```":                 "# T\n```sh\nx\n```",
	} {
		if got := unfence(in); got != want {
			t.Errorf("unfence(%q) = %q", in, got)
		}
	}
}

// Round 1 leaves a broken and a missing page and tampers with a source;
// round 2 is told so and fixes them; the translation follows.
func TestDocsRepairsAndResumes(t *testing.T) {
	d, out := project(t), t.TempDir()
	p := &agent{}
	p.work = func(n int, s provider.AgentSpec) error {
		src, _ := os.ReadFile(filepath.Join(s.Dir, "sources", "readme.md"))
		if !strings.Contains(string(src), "demo --all") {
			t.Errorf("round %d: source missing or changed: %q", n, src)
		}
		switch n {
		case 1:
			put(t, s.Dir, "demo.tldr.md", "no page")
			_ = os.WriteFile(filepath.Join(s.Dir, "sources", "readme.md"), []byte("tampered"), 0o644)
		case 2:
			if !strings.Contains(s.Task, "the first line must be") || !strings.Contains(s.Task, "out/acronyms.demo") {
				t.Errorf("repair task: %s", s.Task)
			}
			put(t, s.Dir, "demo.tldr.md", good["tldr"])
			put(t, s.Dir, "acronyms.demo", good["wtf"])
		case 3:
			if !strings.Contains(s.Task, "into Polish") || !strings.Contains(s.Task, "out/pl/demo.tldr.md") {
				t.Errorf("translation task: %s", s.Task)
			}
			put(t, s.Dir, "pl/demo.tldr.md", strings.Replace(good["tldr"], "Shows things", "Pokazuje rzeczy", 1))
			put(t, s.Dir, "demo.tldr.md", "damaged by the translator")
			put(t, s.Dir, "pl/acronyms.demo", "API\tinterfejs programistyczny\n")
		}
		return nil
	}
	e := newEngine(t, p)
	j := DocsJob{Topic: d, Formats: []string{"wtf", "tldr"}, Langs: []string{"pl"}, Out: out, Save: true,
		Steps: provider.Unlimited, Time: provider.Unlimited}
	rep, err := Docs(context.Background(), e, j)
	if err != nil || rep.Rounds != 3 || len(rep.Written) != 4 {
		t.Fatalf("%v %+v", err, rep)
	}
	if s := p.specs[0]; !s.NoRun || s.Net || s.ReadOnly || s.Steps != provider.Unlimited || s.Timeout != provider.Unlimited {
		t.Errorf("agent spec: %+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "demo.tldr.md")); string(b) != good["tldr"] {
		t.Errorf("original damaged by the translation round: %s", b)
	}
	pages, _ := e.Wiki.List()
	if len(pages) != 4 {
		t.Errorf("wiki pages: %+v", pages)
	}

	// Everything is done: no more questions, and a changed copy is kept.
	mine := filepath.Join(out, "demo.tldr.md")
	_ = os.WriteFile(mine, []byte("mine"), 0o644)
	rep, err = Docs(context.Background(), e, j)
	if b, _ := os.ReadFile(mine); err != nil || rep.Rounds != 0 || !rep.Pages[0].Reused || len(rep.Skipped) != 1 || string(b) != "mine" {
		t.Errorf("second run: %v %+v", err, rep)
	}
}

func TestDocsStopsWithoutProgress(t *testing.T) {
	p := &agent{work: func(int, provider.AgentSpec) error { return errors.New("site refused") }}
	rep, err := Docs(context.Background(), newEngine(t, p), DocsJob{Topic: project(t), Formats: []string{"man"}, Langs: []string{"pl"}})
	if !errors.Is(err, ErrIncomplete) || !strings.Contains(err.Error(), "site refused") || rep.Rounds != staleRounds {
		t.Fatalf("%v %+v", err, rep)
	}
}

// An option no source has is worth one more round, then only a warning.
func TestDocsInventedOption(t *testing.T) {
	p := &agent{}
	p.work = func(n int, s provider.AgentSpec) error {
		if n == 2 && !strings.Contains(s.Task, "no source mentions --bogus") {
			t.Errorf("task: %s", s.Task)
		}
		put(t, s.Dir, "demo.tldr.md", strings.Replace(good["tldr"], "--all", "--bogus", 1))
		return nil
	}
	rep, err := Docs(context.Background(), newEngine(t, p), DocsJob{Topic: project(t), Formats: []string{"tldr"}})
	if err != nil || rep.Rounds != 2 || len(rep.Pages[0].Warnings) != 1 {
		t.Fatalf("%v %+v", err, rep)
	}
}

// The tldr page of another version has an option the installed one lacks.
func TestDocsSourcesDisagree(t *testing.T) {
	d := &docs{e: newEngine(t, &asker{}), name: "demo", dir: t.TempDir(),
		flags: options("demo [-f file] [--all]\n`demo -t type`"), ref: options("demo [-f file] [--all]")}
	_ = os.MkdirAll(filepath.Join(d.dir, "out"), 0o755)
	put(t, d.dir, "demo.tldr.md", strings.Replace(good["tldr"], "{{file}}", "-t {{type}} -f x -z", 1))
	p := Page{Format: "tldr", File: "demo.tldr.md"}
	d.check(&p)
	if got := strings.Join(p.Warnings, "; "); !p.OK || got != "no source mentions -z; the man and info pages of the installed version do not have -t" {
		t.Errorf("%v %q", p.Issues, got)
	}
}

func TestDocsWithoutAgent(t *testing.T) {
	p := &asker{ask: func(_ int, r provider.Request) (string, error) {
		if !strings.Contains(r.Context, "demo --all") {
			t.Errorf("context: %q", r.Context)
		}
		return "```markdown\n" + good["tldr"] + "```", nil
	}}
	rep, err := Docs(context.Background(), newEngine(t, p), DocsJob{Topic: project(t), Formats: []string{"tldr"}})
	if err != nil || !rep.Pages[0].OK {
		t.Fatalf("%v %+v", err, rep)
	}
}

func TestDocsProjectSources(t *testing.T) {
	d := project(t)
	_ = os.MkdirAll(filepath.Join(d, "docs"), 0o755)
	_ = os.WriteFile(filepath.Join(d, "docs", "config.md"), []byte("# Config"), 0o644)
	for _, f := range []string{"docs/tokens.md", "secrets/prod.md", "notes.txt", "private.md"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(d, f)), 0o755)
		_ = os.WriteFile(filepath.Join(d, f), []byte("hunter2"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(d, "docs", "tips.txt"), []byte("tips"), 0o644)
	_ = os.WriteFile(filepath.Join(d, ".gitignore"), []byte("private.md\n"), 0o644)
	want := "readme.md docs-config.md docs-tips.txt.md"
	if exec.Command("git", "-C", d, "init", "-q").Run() != nil {
		want += " private.md" // no git: nothing is ignored
	}
	rep, err := Docs(context.Background(), newEngine(t, &asker{}), DocsJob{Topic: d, Name: "Other", Formats: []string{"man"}, Plan: true})
	if err != nil || strings.Join(rep.Sources, " ") != want || rep.Pages[0].File != "other.1" {
		t.Errorf("%v %+v", err, rep)
	}
}

// The page belongs where the source has it.
func TestDocsSection(t *testing.T) {
	d := project(t)
	_ = os.MkdirAll(filepath.Join(d, "man"), 0o755)
	_ = os.WriteFile(filepath.Join(d, "man", "demo.8"), []byte(".TH DEMO 8"), 0o644)
	_ = os.WriteFile(filepath.Join(d, "man", "other.5"), []byte(".TH OTHER 5"), 0o644)
	plan := func(sec string) (DocsReport, error) {
		return Docs(context.Background(), newEngine(t, &asker{}), DocsJob{Topic: d, Section: sec, Formats: []string{"man"}, Plan: true})
	}
	for sec, want := range map[string]string{"": "demo.8", "3P": "demo.3p"} {
		if rep, err := plan(sec); err != nil || rep.Pages[0].File != want {
			t.Errorf("section %q: %v %+v", sec, err, rep)
		}
	}
	if _, err := plan("../1"); err == nil {
		t.Error("path accepted as a section")
	}
	for text, ok := range map[string]bool{".TH DEMO 8 x": true, `.TH "DE MO" "8"`: true, ".TH DEMO 1": false} {
		if bad := checkSection(text, "8"); (len(bad) == 0) != ok {
			t.Errorf("%s: %v", text, bad)
		}
	}
	if r := Formats[0].rules("8"); !strings.Contains(r, "section number 8") || strings.Contains(r, "SECTION") {
		t.Error(r)
	}
}

func TestDocsInput(t *testing.T) {
	e := newEngine(t, &asker{})
	ctx := context.Background()
	if _, err := Docs(ctx, e, DocsJob{Topic: "no-such-topic-xyzzy"}); !errors.Is(err, ErrNoSources) {
		t.Errorf("unknown topic: %v", err)
	}
	if _, err := Docs(ctx, e, DocsJob{Topic: project(t), Formats: []string{"pdf"}}); err == nil {
		t.Error("unknown format accepted")
	}
	if _, err := Languages([]string{"../x"}); err == nil {
		t.Error("path accepted as a language")
	}
	if l, err := Languages([]string{"pl", "all", "pt_BR"}); err != nil || len(l) != len(CommonLanguages)+1 {
		t.Errorf("%v %v", l, err)
	}
}

var numbered = regexp.MustCompile(`(?s)` + "```json\n(.*)```")

// strs returns the strings a translation request carries.
func strs(t *testing.T, r provider.Request) map[string]string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal([]byte(numbered.FindStringSubmatch(r.Prompt)[1]), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLocales(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "en.json")
	_ = os.WriteFile(src, []byte(`{"a":{"hi":"Hello %s","bye":"Bye {name}"},"max":3,"old":"Old","pad":"  <b> "}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "pl.json"), []byte(`{"old":"Moje","extra":"zostaje"}`), 0o644)
	p := &asker{}
	p.ask = func(n int, r provider.Request) (string, error) {
		m := strs(t, r)
		for k, v := range m {
			m[k] = "PL " + v
			if n == 1 && strings.Contains(v, "%s") {
				m[k] = "PL Hello" // loses the verb
			}
		}
		if n == 2 && (len(m) != 1 || !strings.Contains(r.Prompt, "format verbs must be [%s]")) {
			t.Errorf("second message: %s", r.Prompt)
		}
		b, _ := json.Marshal(m)
		return "Here {you} are:\n```json\n" + string(b) + "\n```", nil
	}
	rep, err := Locales(context.Background(), newEngine(t, p), LocalesJob{File: src, Langs: []string{"pl"}, Out: dir})
	if err != nil || rep.Rounds != 2 || rep.Locales[0].Kept != 1 || rep.Locales[0].Added != 3 {
		t.Fatalf("%v %+v", err, rep)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "pl.json"))
	want := `{
  "a": {
    "hi": "PL Hello %s",
    "bye": "PL Bye {name}"
  },
  "max": 3,
  "old": "Moje",
  "pad": "  PL <b> ",
  "extra": "zostaje"
}
`
	if string(got) != want {
		t.Errorf("pl.json: %s", got)
	}
	if _, err := Locales(context.Background(), newEngine(t, p), LocalesJob{File: src, Langs: []string{"en"}, Out: dir}); err == nil {
		t.Error("the source catalog would be its own translation")
	}
}

func TestLocalesKeysAndFailure(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "pl.json")
	_ = os.WriteFile(src, []byte(`{"Good":"Dobrze","Bad":"Źle"}`), 0o644)
	p := &asker{}
	p.ask = func(n int, r provider.Request) (string, error) {
		if n > 1 {
			return "", errors.New("limit reached")
		}
		if m := strs(t, r); len(m) != 1 || m["1"] != "Good" {
			t.Errorf("keys: %v", m)
		}
		return `{"1":"Gut"}`, nil
	}
	rep, err := Locales(context.Background(), newEngine(t, p), LocalesJob{File: src, Langs: []string{"de"}, Keys: true, Chunk: 1})
	if !errors.Is(err, ErrIncomplete) || !strings.Contains(err.Error(), "limit reached") {
		t.Fatalf("%v", err)
	}
	l := rep.Locales[0]
	if b, _ := os.ReadFile(l.File); !strings.Contains(string(b), `"Good": "Gut"`) || len(l.Missing) != 1 {
		t.Errorf("partial work lost: %s %+v", b, l)
	}
}

func TestBadTranslation(t *testing.T) {
	for _, c := range []struct {
		s, t string
		ok   bool
	}{
		{"%s of %d", "%d z %s", false},
		{"%s of %d", "%s z %d", true},
		{"100% done", "gotowe w 100%", true},
		{"{{a}} ${b}", "${b} {{a}}", true},
		{"{a}", "{b}", false},
		{"a\nb", "a b", false},
		{"%(user)s has %(n)d", "%(n)d ma %(user)s", true},
		{"%(user)s", "%(osoba)s", false},
		{"%1$s of %2$s", "%2$s z %1$s", true},
		{"%{count} files", "{count} plików", false},
		{"Hi { $name }", "Cześć {$name}", true},
		{"Hi { $name }", "Cześć", false},
	} {
		if got := badTranslation(c.s, c.t); (got == "") != c.ok {
			t.Errorf("%q → %q: %q", c.s, c.t, got)
		}
	}
}
