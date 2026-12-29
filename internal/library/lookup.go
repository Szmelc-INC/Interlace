package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Looker is a source that opens a page by its plain name ("tar", "ls(1)",
// "Archiving and compression") instead of by an item ID from List. Every
// documentation reader (man, tldr, info, cheat.sh, Arch wiki, …) is a
// Source that also implements Looker; `interlace doc` and the TUI lookup
// row find them through Sources, so a new format plugs in with Register.
type Looker interface {
	Source
	// Lookup returns ErrNoPage when the source has nothing under name.
	Lookup(ctx context.Context, name string) (Doc, error)
}

// Remote marks a source that needs the network for pages it has not
// cached. Lookup skips remote sources unless asked or nothing local hit.
type Remote interface {
	Remote() bool
}

// ErrNoPage means a reader has no page with that name.
var ErrNoPage = errors.New("no page")

// Hit is one page found by Lookup.
type Hit struct {
	Source string `json:"source"`
	Doc
}

// LookupOptions narrows Lookup.
type LookupOptions struct {
	Only   []string // source IDs to try, in this order (remote ones included)
	Online bool     // also try remote sources when a local one hit
}

// DocOrder ranks the readers for `interlace doc`: the short answer first.
// Readers not listed here follow in registration order.
var DocOrder = []string{"tldr", "man", "info", "cheat", "archwiki"}

// Lookers returns the sources that implement Looker, ranked by DocOrder.
func Lookers(srcs []Source) []Looker {
	var out []Looker
	for _, s := range srcs {
		if l, ok := s.(Looker); ok {
			out = append(out, l)
		}
	}
	rank := func(id string) int {
		if i := slices.Index(DocOrder, id); i >= 0 {
			return i
		}
		return len(DocOrder)
	}
	slices.SortStableFunc(out, func(a, b Looker) int { return rank(a.ID()) - rank(b.ID()) })
	return out
}

// IsRemote reports whether s needs the network for uncached pages.
func IsRemote(s Source) bool { return isRemote(s) }

func isRemote(s Source) bool {
	r, ok := s.(Remote)
	return ok && r.Remote()
}

// Lookup asks the readers for name. Without Only it tries every local
// reader, then the remote ones when Online is set or nothing local hit.
// errs holds real failures (a missing page is not one).
func Lookup(ctx context.Context, srcs []Source, name string, o LookupOptions) (hits []Hit, errs []error) {
	all := Lookers(srcs)
	try := func(l Looker) {
		d, err := l.Lookup(ctx, name)
		switch {
		case errors.Is(err, ErrNoPage):
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", l.ID(), err))
		default:
			hits = append(hits, Hit{Source: l.ID(), Doc: d})
		}
	}
	if len(o.Only) > 0 {
		for _, id := range o.Only {
			i := slices.IndexFunc(all, func(l Looker) bool { return l.ID() == id })
			if i < 0 {
				errs = append(errs, fmt.Errorf("%s: %w", id, ErrNoReader))
				continue
			}
			try(all[i])
		}
		return hits, errs
	}
	for _, l := range all {
		if !isRemote(l) {
			try(l)
		}
	}
	if o.Online || len(hits) == 0 {
		for _, l := range all {
			if isRemote(l) {
				try(l)
			}
		}
	}
	return hits, errs
}

// ErrNoReader means a source ID is unknown or its tool is not installed.
var ErrNoReader = errors.New("reader not available (see interlace doc --sources)")

// lookupPrefix marks the TUI row that looks the filter text up by name.
const lookupPrefix = "\x00lookup:"

// LookupItem is the row the TUI adds to a Looker's list: opening it looks
// q up by name, so pages the list does not hold are reachable too.
func LookupItem(q string) Item {
	return Item{ID: lookupPrefix + q, Title: q, Subtitle: "↵ look up by name", Tag: "?"}
}

// IsLookup reports whether id is a LookupItem.
func IsLookup(id string) bool { return strings.HasPrefix(id, lookupPrefix) }

// WithLookup adds LookupItem(q) to items of a Looker unless a title is q.
func WithLookup(s Source, items []Item, q string) []Item {
	q = strings.TrimSpace(q)
	if _, ok := s.(Looker); !ok || q == "" {
		return items
	}
	for _, it := range items {
		if strings.EqualFold(it.Title, q) {
			return items
		}
	}
	return append(items, LookupItem(q))
}

// Open renders an item of s; for a LookupItem it calls Lookup.
func Open(ctx context.Context, s Source, id string) (Doc, error) {
	if name, ok := strings.CutPrefix(id, lookupPrefix); ok {
		l, ok := s.(Looker)
		if !ok {
			return Doc{}, ErrNoReader
		}
		d, err := l.Lookup(ctx, name)
		if errors.Is(err, ErrNoPage) {
			err = fmt.Errorf("%s: %w for %q", s.ID(), ErrNoPage, name)
		}
		return d, err
	}
	return s.Get(ctx, id)
}

// Reader describes a documentation reader for `interlace doc --sources`
// and LLM-DOCS.md: what it needs and how to get it.
type Reader struct {
	ID      string `json:"id"`
	Needs   string `json:"needs"`
	Install string `json:"install"`
	Online  bool   `json:"online"` // fetches from the network when not cached
}

// Readers lists the known documentation readers.
var Readers = []Reader{
	{ID: "tldr", Needs: "tldr page cache (tealdeer, tldr, tlrc); else fetched from GitHub", Install: "pacman -S tealdeer && tldr --update"},
	{ID: "man", Needs: "man (man-db or mandoc)", Install: "pacman -S man-db man-pages"},
	{ID: "info", Needs: "info (GNU texinfo)", Install: "pacman -S texinfo"},
	{ID: "cheat", Needs: "network (cheat.sh), cached for a week", Install: "-", Online: true},
	{ID: "archwiki", Needs: "arch-wiki-docs offline; else wiki.archlinux.org", Install: "pacman -S arch-wiki-docs", Online: true},
}

// Fetching and caching for the online readers.

// HTTPTimeout bounds one request of an online reader.
var HTTPTimeout = 8 * time.Second

// Offline reports INTERLACE_OFFLINE: online readers only serve their cache.
func Offline() bool {
	v := os.Getenv("INTERLACE_OFFLINE")
	return v != "" && v != "0" && v != "false"
}

// CacheDir is where online readers keep fetched pages.
func CacheDir() string {
	if d := os.Getenv("INTERLACE_DOC_CACHE"); d != "" {
		return d
	}
	c, err := os.UserCacheDir()
	if err != nil {
		c = os.TempDir()
	}
	return filepath.Join(c, "interlace", "doc")
}

var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func cachePath(kind, key string) string {
	return filepath.Join(CacheDir(), kind, unsafeKey.ReplaceAllString(key, "_"))
}

// userAgent names curl because cheat.sh sends plain text only to clients it
// knows as command-line ones and an HTML page to all others.
const userAgent = "interlace (+https://github.com/Szmelc-INC/Interlace) curl-compatible"

// isHTML reports whether body is a web page rather than plain text.
func isHTML(body string) bool {
	t := strings.TrimSpace(body)
	t = strings.ToLower(t[:min(len(t), 20)])
	return strings.HasPrefix(t, "<!doctype html") || strings.HasPrefix(t, "<html")
}

// fetchCached returns url's body, served from the cache when younger than
// ttl. missing tells a "not found" body apart (cheat.sh answers 200); a
// cached copy it rejects counts as not cached.
// A failed fetch falls back to a stale copy.
func fetchCached(ctx context.Context, kind, key, url string, ttl time.Duration, missing func(string) bool) (string, error) {
	p := cachePath(kind, key)
	cached := func() (string, bool) {
		b, err := os.ReadFile(p)
		if err != nil || (missing != nil && missing(string(b))) {
			return "", false
		}
		return string(b), true
	}
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) < ttl {
		if body, ok := cached(); ok {
			return body, nil
		}
	}
	stale := func(err error) (string, error) {
		if body, ok := cached(); ok {
			return body, nil
		}
		return "", err
	}
	if Offline() {
		return stale(ErrNoPage)
	}
	ctx, cancel := context.WithTimeout(ctx, HTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return stale(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return "", ErrNoPage
	}
	if res.StatusCode != http.StatusOK {
		return stale(fmt.Errorf("GET %s: %s", url, res.Status))
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return stale(err)
	}
	body := string(b)
	if missing != nil && missing(body) {
		return "", ErrNoPage
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
		tmp := p + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, p)
		}
	}
	return body, nil
}

// textDoc wraps pre-formatted text as a Markdown page.
func textDoc(title, text string) Doc {
	return Doc{Title: title, Markdown: fmt.Sprintf("# %s\n\n```text\n%s\n```\n", title, strings.TrimRight(text, "\n"))}
}
