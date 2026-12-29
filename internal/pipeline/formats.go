package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Format is one kind of documentation Docs can write. A new one is a new
// row of Formats.
type Format struct {
	ID      string `json:"id"`
	About   string `json:"about"`
	Pattern string `json:"file"` // file name; NAME is the topic, SECTION that of the manual
	// Rules tell the AI what the file must look like (SECTION as above).
	Rules string `json:"-"`
	// Check returns what is wrong with a file (nothing: it is fine).
	Check func(text string) []string `json:"-"`
	// Fence is the code fence language for the wiki copy of a format that
	// is not Markdown.
	Fence string `json:"-"`
}

// File is the file name for a topic.
func (f Format) File(name, section string) string {
	return strings.NewReplacer("NAME", name, "SECTION", section).Replace(f.Pattern)
}

// rules are Rules for a page in a section.
func (f Format) rules(section string) string {
	return strings.ReplaceAll(f.Rules, "SECTION", section)
}

// Formats lists every format in the order they are written.
var Formats = []Format{
	{
		ID: "man", About: "man page (roff)", Pattern: "NAME.SECTION", Fence: "roff", Check: checkMan,
		Rules: "A man page in roff with the classic man macros, ready for `man -l`. First line: .TH, the name of the subject in capitals, the section number SECTION. Use only man macros (.TP, .B, .I, .BR, .PP, .EX), no mdoc ones such as .Xr or .Nm. Sections with .SH: NAME (one line `name \\- summary`), SYNOPSIS, DESCRIPTION, OPTIONS (.TP per option), then COMMANDS, FILES, ENVIRONMENT, EXIT STATUS, EXAMPLES and SEE ALSO where the sources support them. Section names stay in English. Escape literal hyphens of options as \\-. Never use .so, .sy, .pi or .open.",
	},
	{
		ID: "tldr", About: "tldr-pages entry", Pattern: "NAME.tldr.md", Check: checkTLDR,
		Rules: "A tldr-pages page in Markdown: `# name`, one or two `> description` lines, then 3 to 8 examples. Each example is a line `- What it does:`, an empty line and one command in single backticks with {{placeholders}}. Nothing else.",
	},
	{
		ID: "cheat", About: "cheat sheet (cheat, cheat.sh)", Pattern: "NAME.cheat", Fence: "sh", Check: checkCheat,
		Rules: "A cheat sheet as used by cheat and cheat.sh: plain text, not Markdown. A comment line `# To do something:` followed by the command line(s) that do it, groups separated by an empty line. At least 5 groups, no code fences.",
	},
	{
		ID: "wtf", About: "acronym database for wtf(6)", Pattern: "acronyms.NAME", Fence: "text", Check: checkWTF,
		Rules: "An acronym database for wtf(6): one entry per line, the acronym or term in capitals, ONE TAB character, its meaning. No header, no empty lines, no Markdown, sorted. Only acronyms and terms that matter for the topic.",
	},
	{
		ID: "wiki", About: "wiki article (Markdown)", Pattern: "NAME.wiki.md", Check: checkWiki,
		Rules: "A thorough wiki article in Markdown: one `# Title`, an introduction, then at least four `## ` sections such as Overview, Installation, Usage, Configuration, Tips, Troubleshooting, See also, each with real content and fenced examples.",
	},
}

// FormatIDs lists the format names.
func FormatIDs() []string {
	var out []string
	for _, f := range Formats {
		out = append(out, f.ID)
	}
	return out
}

// PickFormats returns the named formats in writing order; none means all.
func PickFormats(ids []string) ([]Format, error) {
	if len(ids) == 0 {
		return Formats, nil
	}
	for _, id := range ids {
		if !slices.Contains(FormatIDs(), id) {
			return nil, fmt.Errorf("unknown format %q (known: %s)", id, strings.Join(FormatIDs(), ", "))
		}
	}
	var out []Format
	for _, f := range Formats {
		if slices.Contains(ids, f.ID) {
			out = append(out, f)
		}
	}
	return out, nil
}

var (
	// Requests that read files or run programs when the page is shown.
	roffUnsafe = regexp.MustCompile(`(?m)^[.'][ \t]*(so|sy|pi|open|opena|mso|cf|trf|pso)\b`)
	roffHead   = regexp.MustCompile(`(?m)^\.TH[ \t]+\S+[ \t]+\S+`)
	groffLine  = regexp.MustCompile(`<standard input>:(\d+): (.*)`)
	roffSec    = regexp.MustCompile(`(?m)^\.TH[ \t]+(?:"[^"\n]*"|\S+)[ \t]+"?([^"\s]+)`)
	roffTitle  = regexp.MustCompile(`(?m)^\.TH[ \t]+"?NAME\b`)
	roffFont   = regexp.MustCompile(`\\f(\[[^\]]*\]|\(..|.)`)
	wtfLine    = regexp.MustCompile(`^\S[^\t]*\t+\S`)
	shortRe    = regexp.MustCompile(`^-[A-Za-z0-9]$`)
	flagRe     = regexp.MustCompile(`(?:^|[^\w-])(--[A-Za-z0-9][A-Za-z0-9-]*)`)
)

func checkMan(s string) []string {
	var bad []string
	if !roffHead.MatchString(s) {
		bad = append(bad, "no line `.TH`, name, section number")
	} else if roffTitle.MatchString(s) {
		bad = append(bad, "the .TH line says NAME instead of the name of the subject")
	}
	for _, sec := range []string{"NAME", "SYNOPSIS", "DESCRIPTION"} {
		if !regexp.MustCompile(`(?m)^\.SH[ \t]+"?` + sec + `"?[ \t]*$`).MatchString(s) {
			bad = append(bad, "no `.SH "+sec+"` section")
		}
	}
	if m := roffUnsafe.FindString(s); m != "" {
		// Do not render it: these are what makes rendering unsafe.
		return append(bad, "forbidden request "+strings.TrimSpace(m))
	}
	return append(bad, groff(s)...)
}

// manSection is a section of the manual: 1, 3p, 1ssl, n.
var manSection = regexp.MustCompile(`^([1-9][a-z0-9]{0,7}|[ln])$`)

// checkSection reports a .TH line that puts the page elsewhere.
func checkSection(text, section string) []string {
	if m := roffSec.FindStringSubmatch(text); m != nil && !strings.EqualFold(m[1], section) {
		return []string{fmt.Sprintf("the .TH line says section %s, the page belongs to section %s", m[1], section)}
	}
	return nil
}

// groff renders the page when groff is installed and returns its warnings.
func groff(s string) []string {
	bin, err := exec.LookPath("groff")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-S", "-k", "-man", "-Tutf8", "-z", "-wmac")
	cmd.Stdin = strings.NewReader(s)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err = cmd.Run()
	if ctx.Err() != nil {
		return []string{"groff does not finish rendering it"}
	}
	var bad []string
	lines := strings.Split(s, "\n")
	for _, l := range strings.Split(strings.TrimSpace(errs.String()), "\n") {
		if l != "" && len(bad) < 5 {
			bad = append(bad, explain(l, lines))
		}
	}
	if err != nil && len(bad) == 0 {
		bad = append(bad, "groff: "+err.Error())
	}
	return bad
}

// explain adds the line a groff warning is about; a bare "name '..' not
// defined" does not tell an AI what to change.
func explain(warning string, lines []string) string {
	m := groffLine.FindStringSubmatch(warning)
	if m == nil {
		return warning
	}
	n, _ := strconv.Atoi(m[1])
	if n < 1 || n > len(lines) {
		return warning
	}
	out := fmt.Sprintf("line %d `%s`: %s", n, lines[n-1], m[2])
	if strings.Contains(m[2], "not defined") {
		out += " (not a man macro, so the line is lost; if it is text that begins with a dot or an apostrophe, put \\& before it)"
	}
	return out
}

func checkTLDR(s string) []string {
	var bad []string
	var desc, titles, cmds int
	for _, l := range strings.Split(s, "\n") {
		switch {
		case strings.HasPrefix(l, "> "):
			desc++
		case strings.HasPrefix(l, "- "):
			titles++
		case strings.HasPrefix(l, "`") && !strings.HasPrefix(l, "```"):
			cmds++
		case strings.HasPrefix(l, "```"):
			return []string{"code fences are not allowed; use one `command` line per example"}
		}
	}
	if !strings.HasPrefix(s, "# ") {
		bad = append(bad, "the first line must be `# name`")
	}
	if desc == 0 {
		bad = append(bad, "no `> description` line")
	}
	if titles < 3 || titles > 8 {
		bad = append(bad, fmt.Sprintf("%d examples, want 3 to 8", titles))
	}
	if titles != cmds {
		bad = append(bad, fmt.Sprintf("%d example descriptions but %d command lines", titles, cmds))
	}
	return bad
}

func checkCheat(s string) []string {
	if strings.Contains(s, "```") {
		return []string{"code fences are not allowed in a cheat sheet"}
	}
	groups, comment := 0, false
	for _, l := range strings.Split(s, "\n") {
		switch l = strings.TrimSpace(l); {
		case strings.HasPrefix(l, "#"):
			comment = true
		case l != "" && comment:
			groups, comment = groups+1, false
		}
	}
	if groups < 5 {
		return []string{fmt.Sprintf("%d groups of a `# comment` and its command, want at least 5", groups)}
	}
	return nil
}

func checkWTF(s string) []string {
	var bad []string
	for i, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if !wtfLine.MatchString(l) {
			bad = append(bad, fmt.Sprintf("line %d is not ACRONYM<TAB>meaning", i+1))
		}
		if len(bad) == 5 {
			break
		}
	}
	return bad
}

func checkWiki(s string) []string {
	var bad []string
	h2, code := 0, false
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			code = !code
		} else if !code && strings.HasPrefix(l, "## ") {
			h2++
		}
	}
	if !strings.HasPrefix(s, "# ") {
		bad = append(bad, "the first line must be `# Title`")
	}
	if h2 < 4 {
		bad = append(bad, fmt.Sprintf("%d `## ` sections, want at least 4", h2))
	}
	if len(s) < 1200 {
		bad = append(bad, "too short for an article (under 1200 characters)")
	}
	if code {
		bad = append(bad, "a code fence is not closed")
	}
	return bad
}

// flags returns the long options a text mentions, sorted. roff escapes are
// resolved first, so \-\-all counts as --all.
func flags(s string) []string {
	s = plainHyphens(s)
	var out []string
	for _, m := range flagRe.FindAllStringSubmatch(s, -1) {
		out = append(out, strings.TrimRight(m[1], "-"))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// shortFlags returns the one-letter options a text mentions (-t), sorted.
func shortFlags(s string) []string {
	s = plainHyphens(s)
	var out []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" \t\r\n[]()|,`'\"/*", r) }) {
		if w = strings.TrimRight(w, ".:;="); shortRe.MatchString(w) {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func plainHyphens(s string) string {
	s = roffFont.ReplaceAllString(s, "")
	return strings.NewReplacer(`\-`, "-", "\u2010", "-", "\u2011", "-", "\u2212", "-").Replace(s)
}

// options is flags and shortFlags together.
func options(s string) []string { return append(flags(s), shortFlags(s)...) }

// missing returns the values of want that have lacks.
func missing(want, have []string) []string {
	var out []string
	for _, w := range want {
		if !slices.Contains(have, w) {
			out = append(out, w)
		}
	}
	return out
}
