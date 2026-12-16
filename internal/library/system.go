package library

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

func init() {
	Register(22, func(*engine.Engine) Source {
		if _, err := exec.LookPath("man"); err != nil {
			return nil
		}
		return manSource{}
	})
	Register(24, func(*engine.Engine) Source {
		if dir := TldrDir(); dir != "" {
			return tldrSource{dir}
		}
		return nil
	})
	Register(50, func(e *engine.Engine) Source {
		if c, ok := e.Provider.(provider.Chainer); ok {
			return chainSource{c}
		}
		return nil
	})
	Register(60, func(e *engine.Engine) Source {
		if p, ok := e.Provider.(provider.Prompter); ok {
			return promptSource{p}
		}
		return nil
	})
}

// Man pages, from the system index (man -k) and rendered by man itself.

type manSource struct{}

func (manSource) ID() string    { return "man" }
func (manSource) Title() string { return i18n.T("Man pages") }

var aproposLine = regexp.MustCompile(`^(\S.*?)\s+\(([^)]+)\)\s+-\s+(.*)$`)

func (manSource) List(ctx context.Context) ([]Item, error) {
	out, err := exec.CommandContext(ctx, "man", "-k", ".").Output()
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("man -k: %w (run mandb to build the index)", err)
	}
	return parseApropos(out), nil
}

func parseApropos(out []byte) []Item {
	var items []Item
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		m := aproposLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		for _, name := range strings.Split(m[1], ", ") {
			items = append(items, Item{ID: m[2] + "/" + name, Title: name, Subtitle: m[3], Tag: m[2], Input: name})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Title < items[j].Title })
	return items
}

// overstrike matches the bold (c\bc) and underline (_\bc) of nroff output.
var overstrike = regexp.MustCompile(".\x08")

func (manSource) Get(ctx context.Context, id string) (Doc, error) {
	sec, name, ok := strings.Cut(id, "/")
	if !ok {
		return Doc{}, fmt.Errorf("bad man id %q", id)
	}
	cmd := exec.CommandContext(ctx, "man", "-P", "cat", sec, name)
	cmd.Env = append(os.Environ(), fmt.Sprintf("MANWIDTH=%d", min(100, max(40, Width(ctx, 80)))), "MAN_KEEP_FORMATTING=0", "GROFF_NO_SGR=1")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return Doc{}, fmt.Errorf("man %s %s: %w", sec, name, err)
	}
	text := overstrike.ReplaceAllString(string(out), "")
	md := fmt.Sprintf("# %s(%s)\n\n```text\n%s\n```\n", name, sec, strings.TrimRight(text, "\n"))
	return Doc{Title: name + "(" + sec + ")", Markdown: md}, nil
}

// tldr pages from the local cache of a tldr client.

// TldrDir finds the cached tldr pages: $TLDR_CACHE_DIR, then the caches of
// the common clients (tldr-python/tlrc, tealdeer).
func TldrDir() string {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	cands := []string{}
	if d := os.Getenv("TLDR_CACHE_DIR"); d != "" {
		cands = append(cands, filepath.Join(d, "pages"), d)
	}
	cands = append(cands,
		filepath.Join(cache, "tldr", "pages"),
		filepath.Join(cache, "tealdeer", "tldr-pages", "pages"),
		filepath.Join(home, ".tldr", "cache", "pages"),
		filepath.Join(cache, "tlrc", "pages"))
	for _, d := range cands {
		if st, err := os.Stat(filepath.Join(d, "common")); err == nil && st.IsDir() {
			return d
		}
	}
	return ""
}

type tldrSource struct{ dir string }

func (tldrSource) ID() string    { return "tldr" }
func (tldrSource) Title() string { return i18n.T("tldr pages") }

// root prefers the translated pages (pages.pl next to pages) for the UI
// language; a page missing there falls back to English in Get.
func (s tldrSource) root() string {
	if l := i18n.Lang(); l != "en" {
		if d := s.dir + "." + l; dirExists(filepath.Join(d, "common")) {
			return d
		}
	}
	return s.dir
}

func (s tldrSource) List(context.Context) ([]Item, error) {
	platforms := []string{"common", runtime.GOOS}
	if runtime.GOOS == "darwin" {
		platforms[1] = "osx"
	}
	seen := map[string]bool{}
	var items []Item
	for _, root := range []string{s.root(), s.dir} {
		for _, p := range platforms {
			ents, _ := os.ReadDir(filepath.Join(root, p))
			for _, e := range ents {
				name := strings.TrimSuffix(e.Name(), ".md")
				if seen[name] || !strings.HasSuffix(e.Name(), ".md") {
					continue
				}
				seen[name] = true
				items = append(items, Item{ID: p + "/" + name, Title: name, Subtitle: tldrDesc(filepath.Join(root, p, e.Name())),
					Tag: p, Input: name, Recipe: "tldr"})
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Title < items[j].Title })
	return items, nil
}

func (s tldrSource) Get(_ context.Context, id string) (Doc, error) {
	for _, root := range []string{s.root(), s.dir} {
		p := filepath.Join(root, filepath.FromSlash(id)+".md")
		if data, err := os.ReadFile(p); err == nil {
			return Doc{Title: filepath.Base(id), Markdown: string(data), Path: p}, nil
		}
	}
	return Doc{}, fmt.Errorf("no tldr page %s", id)
}

// tldrDesc returns the first "> " line of a page, which is its summary.
func tldrDesc(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 0; sc.Scan() && i < 6; i++ {
		if t, ok := strings.CutPrefix(sc.Text(), "> "); ok {
			return t
		}
	}
	return ""
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// WrAPI chains and prompts.

type chainSource struct{ c provider.Chainer }

func (chainSource) ID() string    { return "chains" }
func (chainSource) Title() string { return i18n.T("WrAPI chains") }

func (s chainSource) List(ctx context.Context) ([]Item, error) {
	cs, err := s.c.Chains(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(cs))
	for _, c := range cs {
		var in []string
		for _, i := range c.Inputs {
			in = append(in, i.Name)
		}
		items = append(items, Item{ID: c.Name, Title: c.Name, Subtitle: c.About, Tag: strings.Join(in, ",")})
	}
	return items, nil
}

func (s chainSource) Get(ctx context.Context, id string) (Doc, error) {
	t, err := s.c.ShowChain(ctx, id)
	if err != nil {
		return Doc{}, err
	}
	hint := fmt.Sprintf("\n\n---\n`interlace chain run %s . \"…\"` · `:explain` %s `--runner chain:%s`", id, i18n.T("or any recipe with"), id)
	return Doc{Title: id, Markdown: t + hint}, nil
}

type promptSource struct{ p provider.Prompter }

func (promptSource) ID() string    { return "prompts" }
func (promptSource) Title() string { return i18n.T("WrAPI prompts") }

func (s promptSource) List(ctx context.Context) ([]Item, error) {
	ps, err := s.p.Prompts(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(ps))
	for _, p := range ps {
		kind, _, _ := strings.Cut(p.Name, "/")
		items = append(items, Item{ID: p.Name, Title: p.Name, Subtitle: p.About, Tag: kind})
	}
	return items, nil
}

func (s promptSource) Get(ctx context.Context, id string) (Doc, error) {
	t, err := s.p.ShowPrompt(ctx, id)
	if err != nil {
		return Doc{}, err
	}
	return Doc{Title: id, Markdown: t}, nil
}
