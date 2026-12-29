package library

import (
	"bufio"
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
)

// More documentation readers. Each is a Source + Looker and registers
// itself; nothing else needs to know about it.

func init() {
	Register(25, func(*engine.Engine) Source {
		if _, err := exec.LookPath("info"); err != nil {
			return nil
		}
		return infoSource{}
	})
	Register(26, func(*engine.Engine) Source { return cheatSource{} })
	Register(27, func(*engine.Engine) Source { return archWikiSource{dir: ArchWikiDir()} })
}

// GNU info manuals, located with info -w and printed with info -o -.

type infoSource struct{}

func (infoSource) ID() string    { return "info" }
func (infoSource) Title() string { return i18n.T("Info manuals") }

// infoDirs are the directories whose "dir" file indexes the manuals.
func infoDirs() []string {
	var ds []string
	for _, d := range filepath.SplitList(os.Getenv("INFOPATH")) {
		if d != "" {
			ds = append(ds, d)
		}
	}
	return append(ds, "/usr/share/info", "/usr/local/share/info")
}

var infoDirLine = regexp.MustCompile(`^\* ([^:]+):\s*\(([^)]+)\)([^.]*)\.\s*(.*)$`)

func (infoSource) List(context.Context) ([]Item, error) {
	seen := map[string]bool{}
	var items []Item
	for _, d := range infoDirs() {
		f, err := os.Open(filepath.Join(d, "dir"))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			m := infoDirLine.FindStringSubmatch(sc.Text())
			if m == nil {
				continue
			}
			id := m[2] + "/" + strings.TrimSpace(m[3])
			if seen[id] {
				continue
			}
			seen[id] = true
			items = append(items, Item{ID: id, Title: m[1], Subtitle: strings.TrimSpace(m[4]), Tag: m[2], Input: m[2]})
		}
		f.Close()
	}
	sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
	return items, nil
}

// Get opens "file/node" (node may be empty for the top node).
func (infoSource) Get(ctx context.Context, id string) (Doc, error) {
	file, node, _ := strings.Cut(id, "/")
	args := []string{"--file", file, "-o", "-"}
	if node != "" {
		args = append(args, "--node", node)
	}
	return runInfo(ctx, file, args)
}

func runInfo(ctx context.Context, title string, args []string) (Doc, error) {
	cmd := exec.CommandContext(ctx, "info", args...)
	cmd.Env = append(os.Environ(), "INFO_PRINT_COMMAND=")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return Doc{}, fmt.Errorf("info %s: %w", title, err)
	}
	return textDoc(title+" (info)", string(out)), nil
}

// Lookup checks info -w first: for unknown names info prints nothing (or
// "*manpages*" and then the man page, which the man reader already has).
func (infoSource) Lookup(ctx context.Context, name string) (Doc, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, "-") {
		return Doc{}, ErrNoPage
	}
	out, _ := exec.CommandContext(ctx, "info", "-w", name).Output()
	path := strings.TrimSpace(string(out))
	if path == "" || strings.HasPrefix(path, "*") {
		return Doc{}, ErrNoPage
	}
	return runInfo(ctx, name, []string{"-o", "-", name})
}

// cheat.sh: community cheat sheets over HTTP, cached for a week.

// CheatURL is the cheat.sh endpoint (self-hosted instances work too).
var CheatURL = "https://cheat.sh"

type cheatSource struct{}

func (cheatSource) ID() string    { return "cheat" }
func (cheatSource) Title() string { return i18n.T("cheat.sh") }
func (cheatSource) Remote() bool  { return true }

func cheatMissing(body string) bool {
	t := strings.TrimSpace(body)
	return t == "" || isHTML(t) || strings.HasPrefix(t, "Unknown topic") || strings.Contains(t[:min(len(t), 200)], "Unknown cheat sheet")
}

func (cheatSource) List(ctx context.Context) ([]Item, error) {
	body, err := fetchCached(ctx, "cheat", ":list", CheatURL+"/:list", 7*24*time.Hour, cheatMissing)
	if err != nil {
		return nil, fmt.Errorf("cheat.sh: %w", err)
	}
	var items []Item
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, ":") {
			continue
		}
		items = append(items, Item{ID: l, Title: l, Input: l})
	}
	return items, nil
}

func (s cheatSource) Get(ctx context.Context, id string) (Doc, error) {
	return s.Lookup(ctx, id)
}

func (cheatSource) Lookup(ctx context.Context, name string) (Doc, error) {
	topic := strings.Join(strings.Fields(name), "+")
	if topic == "" || strings.HasPrefix(topic, ":") || strings.Contains(topic, "..") {
		return Doc{}, ErrNoPage
	}
	// ?T drops the terminal colors; the topic keeps its "/" (go/for, lang/:list).
	u := CheatURL + "/" + strings.ReplaceAll(url.PathEscape(topic), "%2F", "/") + "?T"
	body, err := fetchCached(ctx, "cheat", topic, u, 7*24*time.Hour, cheatMissing)
	if err != nil {
		return Doc{}, err
	}
	return textDoc(name+" (cheat.sh)", body), nil
}

// Arch wiki: the offline arch-wiki-docs HTML when installed, else the
// page source from wiki.archlinux.org (cached for a week).

// ArchWikiURL is the MediaWiki base of the Arch wiki.
var ArchWikiURL = "https://wiki.archlinux.org"

// ArchWikiDir finds the arch-wiki-docs HTML pages ($ARCH_WIKI_DIR first).
func ArchWikiDir() string {
	for _, d := range []string{os.Getenv("ARCH_WIKI_DIR"), "/usr/share/doc/arch-wiki/html/en"} {
		if d != "" && dirExists(d) {
			return d
		}
	}
	return ""
}

type archWikiSource struct{ dir string }

func (archWikiSource) ID() string      { return "archwiki" }
func (archWikiSource) Title() string   { return i18n.T("Arch wiki") }
func (s archWikiSource) Remote() bool  { return s.dir == "" }
func (s archWikiSource) offline() bool { return s.dir != "" }

// List shows the offline pages, or the pages fetched so far.
func (s archWikiSource) List(context.Context) ([]Item, error) {
	dir, ext := s.dir, ".html"
	if dir == "" {
		dir, ext = filepath.Join(CacheDir(), "archwiki"), ""
	}
	ents, err := os.ReadDir(dir)
	if err != nil && s.offline() {
		return nil, err
	}
	var items []Item
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ext) || strings.HasSuffix(n, ".tmp") {
			continue
		}
		t := strings.ReplaceAll(strings.TrimSuffix(n, ext), "_", " ")
		items = append(items, Item{ID: t, Title: t, Input: t})
	}
	return items, nil
}

func (s archWikiSource) Get(ctx context.Context, id string) (Doc, error) {
	return s.Lookup(ctx, id)
}

// wikiTitle normalizes a MediaWiki title: spaces as "_", first letter upper.
func wikiTitle(name string) string {
	t := strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), "_")
	if r, n := utf8.DecodeRuneInString(t); n > 0 {
		t = string(unicode.ToUpper(r)) + t[n:]
	}
	return t
}

var wikiRedirect = regexp.MustCompile(`(?i)^\s*#redirect\s*\[\[([^\]|#]+)`)

func (s archWikiSource) Lookup(ctx context.Context, name string) (Doc, error) {
	title := wikiTitle(name)
	if title == "" || strings.ContainsAny(title, `/\`) && s.offline() || strings.HasPrefix(title, ".") {
		return Doc{}, ErrNoPage
	}
	if s.offline() {
		p := filepath.Join(s.dir, title+".html")
		b, err := os.ReadFile(p)
		if err != nil {
			return Doc{}, ErrNoPage
		}
		d := textDoc(strings.ReplaceAll(title, "_", " ")+" (Arch wiki)", htmlText(string(b)))
		d.Path = p
		return d, nil
	}
	for hop := 0; hop < 3; hop++ {
		u := ArchWikiURL + "/index.php?action=raw&title=" + url.QueryEscape(title)
		body, err := fetchCached(ctx, "archwiki", title, u, 7*24*time.Hour, func(b string) bool { return strings.TrimSpace(b) == "" })
		if err != nil {
			return Doc{}, err
		}
		if m := wikiRedirect.FindStringSubmatch(body); m != nil {
			title = wikiTitle(m[1])
			continue
		}
		t := strings.ReplaceAll(title, "_", " ")
		md := "# " + t + "\n\n" + wikiMarkdown(body) + "\n\n---\n" + ArchWikiURL + "/title/" + url.PathEscape(title) + "\n"
		return Doc{Title: t + " (Arch wiki)", Markdown: md, Path: cachePath("archwiki", title)}, nil
	}
	return Doc{}, ErrNoPage
}

// wikiMarkdown turns the common MediaWiki markup into Markdown. It is a
// reading aid, not a full parser: unknown templates are dropped.
var (
	wikiHeading  = regexp.MustCompile(`(?m)^(={2,6})\s*(.*?)\s*={2,6}\s*$`)
	wikiCategory = regexp.MustCompile(`(?m)^\[\[(?:Category|[a-z]{2}(?:-[a-z]+)?):[^\]]*\]\]\s*\n?`)
	wikiCode     = regexp.MustCompile(`\{\{(?:ic|man\|\d+)\|(?:1=)?([^{}]*)\}\}`)
	wikiBlock    = regexp.MustCompile(`(?s)\{\{(?:bc|hc)\|(?:1=)?(.*?)\}\}`)
	wikiPkg      = regexp.MustCompile(`\{\{(?:Pkg|AUR|Grp|App\|[^{}|]*)\|([^{}|]*)[^{}]*\}\}`)
	wikiNote     = regexp.MustCompile(`\{\{(?:Note|Tip|Warning)\|(?:1=)?([^{}]*)\}\}`)
	wikiTemplate = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	wikiLinkText = regexp.MustCompile(`\[\[[^\]|]*\|([^\]]*)\]\]`)
	wikiLink     = regexp.MustCompile(`\[\[([^\]]*)\]\]`)
	wikiExtLink  = regexp.MustCompile(`\[(https?://[^\s\]]+)\s+([^\]]+)\]`)
	wikiBold     = regexp.MustCompile(`'''(.*?)'''`)
	wikiItalic   = regexp.MustCompile(`''(.*?)''`)
	wikiBlank    = regexp.MustCompile(`\n{3,}`)
)

func wikiMarkdown(src string) string {
	s := wikiCategory.ReplaceAllString(src, "")
	s = wikiBlock.ReplaceAllString(s, "\n```\n$1\n```\n")
	s = wikiCode.ReplaceAllString(s, "`$1`")
	s = wikiPkg.ReplaceAllString(s, "$1")
	s = wikiNote.ReplaceAllString(s, "> $1")
	for range 3 { // nested templates, innermost first
		s = wikiTemplate.ReplaceAllString(s, "")
	}
	s = wikiHeading.ReplaceAllStringFunc(s, func(h string) string {
		m := wikiHeading.FindStringSubmatch(h)
		return strings.Repeat("#", len(m[1])) + " " + m[2]
	})
	s = wikiLinkText.ReplaceAllString(s, "$1")
	s = wikiLink.ReplaceAllString(s, "$1")
	s = wikiExtLink.ReplaceAllString(s, "[$2]($1)")
	s = wikiBold.ReplaceAllString(s, "**$1**")
	s = wikiItalic.ReplaceAllString(s, "_${1}_")
	s = strings.ReplaceAll(s, "<br>", "\n")
	return strings.TrimSpace(wikiBlank.ReplaceAllString(s, "\n\n"))
}

var (
	htmlDrop  = regexp.MustCompile(`(?is)<(script|style|head|nav)\b.*?</(script|style|head|nav)>`)
	htmlBreak = regexp.MustCompile(`(?i)<(br|/p|/div|/h\d|/li|/tr|/pre)\b[^>]*>`)
	htmlTag   = regexp.MustCompile(`(?s)<[^>]*>`)
)

// htmlText is a plain-text view of an offline wiki page.
func htmlText(h string) string {
	s := htmlDrop.ReplaceAllString(h, "")
	s = htmlBreak.ReplaceAllString(s, "\n")
	s = html.UnescapeString(htmlTag.ReplaceAllString(s, ""))
	return strings.TrimSpace(wikiBlank.ReplaceAllString(s, "\n\n"))
}
