package library

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type fakeLooker struct {
	id     string
	remote bool
	pages  map[string]string
	calls  *int
}

func (f fakeLooker) ID() string                               { return f.id }
func (f fakeLooker) Title() string                            { return f.id }
func (f fakeLooker) List(context.Context) ([]Item, error)     { return nil, nil }
func (f fakeLooker) Get(context.Context, string) (Doc, error) { return Doc{}, ErrNoPage }
func (f fakeLooker) Remote() bool                             { return f.remote }
func (f fakeLooker) Lookup(_ context.Context, n string) (Doc, error) {
	if f.calls != nil {
		*f.calls++
	}
	if p, ok := f.pages[n]; ok {
		return Doc{Title: n, Markdown: p}, nil
	}
	return Doc{}, ErrNoPage
}

func TestLookupOrderAndRemote(t *testing.T) {
	var remoteCalls int
	srcs := []Source{
		historySource{}, // not a Looker: ignored
		fakeLooker{id: "man", pages: map[string]string{"tar": "man tar"}},
		fakeLooker{id: "cheat", remote: true, pages: map[string]string{"tar": "cheat tar", "jq": "cheat jq"}, calls: &remoteCalls},
		fakeLooker{id: "tldr", pages: map[string]string{"tar": "tldr tar"}},
	}
	hits, errs := Lookup(context.Background(), srcs, "tar", LookupOptions{})
	if len(errs) != 0 || len(hits) != 2 || hits[0].Source != "tldr" || hits[1].Source != "man" {
		t.Fatalf("local lookup: %+v %v", hits, errs)
	}
	if remoteCalls != 0 {
		t.Fatalf("remote asked although a local reader hit")
	}
	hits, _ = Lookup(context.Background(), srcs, "tar", LookupOptions{Online: true})
	if len(hits) != 3 || hits[2].Source != "cheat" {
		t.Fatalf("online: %+v", hits)
	}
	hits, _ = Lookup(context.Background(), srcs, "jq", LookupOptions{})
	if len(hits) != 1 || hits[0].Source != "cheat" {
		t.Fatalf("remote fallback: %+v", hits)
	}
	hits, errs = Lookup(context.Background(), srcs, "tar", LookupOptions{Only: []string{"man", "nope"}})
	if len(hits) != 1 || hits[0].Source != "man" || len(errs) != 1 || !errors.Is(errs[0], ErrNoReader) {
		t.Fatalf("only: %+v %v", hits, errs)
	}
}

func TestOpenLookupItem(t *testing.T) {
	s := fakeLooker{id: "man", pages: map[string]string{"tar": "man tar"}}
	items := WithLookup(s, []Item{{ID: "1/ls", Title: "ls"}}, "tar")
	if len(items) != 2 || !IsLookup(items[1].ID) {
		t.Fatalf("lookup row: %+v", items)
	}
	if got := WithLookup(s, items[:1], "LS"); len(got) != 1 {
		t.Fatalf("exact title must not add a row: %+v", got)
	}
	d, err := Open(context.Background(), s, items[1].ID)
	if err != nil || d.Markdown != "man tar" {
		t.Fatalf("open: %+v %v", d, err)
	}
	if _, err := Open(context.Background(), s, LookupItem("zzz").ID); !errors.Is(err, ErrNoPage) {
		t.Fatalf("missing: %v", err)
	}
}

func TestFetchCached(t *testing.T) {
	t.Setenv("INTERLACE_DOC_CACHE", t.TempDir())
	t.Setenv("INTERLACE_OFFLINE", "")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte("body"))
		case "/unknown":
			w.Write([]byte("Unknown topic.\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if b, err := fetchCached(ctx, "k", "ok", srv.URL+"/ok", 1<<40, nil); err != nil || b != "body" {
		t.Fatalf("fetch: %q %v", b, err)
	}
	if b, err := fetchCached(ctx, "k", "ok", srv.URL+"/ok", 1<<40, nil); err != nil || b != "body" || hits.Load() != 1 {
		t.Fatalf("cache: %q %v hits=%d", b, err, hits.Load())
	}
	if _, err := fetchCached(ctx, "k", "nf", srv.URL+"/nf", 1<<40, nil); !errors.Is(err, ErrNoPage) {
		t.Fatalf("404: %v", err)
	}
	if _, err := fetchCached(ctx, "k", "u", srv.URL+"/unknown", 1<<40, cheatMissing); !errors.Is(err, ErrNoPage) {
		t.Fatalf("missing body: %v", err)
	}
	// Stale cache serves when the server is gone; offline serves the cache only.
	srv.Close()
	if b, err := fetchCached(ctx, "k", "ok", srv.URL+"/ok", 0, nil); err != nil || b != "body" {
		t.Fatalf("stale: %q %v", b, err)
	}
	t.Setenv("INTERLACE_OFFLINE", "1")
	if _, err := fetchCached(ctx, "k", "other", srv.URL+"/other", 0, nil); !errors.Is(err, ErrNoPage) {
		t.Fatalf("offline: %v", err)
	}
}

func TestArchWikiOnline(t *testing.T) {
	t.Setenv("INTERLACE_DOC_CACHE", t.TempDir())
	t.Setenv("INTERLACE_OFFLINE", "")
	pages := map[string]string{
		"Tar":                       "#redirect [[Archiving and compression]]\n[[Category:Commands]]",
		"Archiving_and_compression": "== Archiving ==\nA [[Wikipedia:File archiver|file archiver]], e.g. ''tar'', {{Pkg|tar}}: {{ic|tar -xf}}.\n[[Category:Commands]]\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := pages[r.URL.Query().Get("title")]; ok && r.URL.Query().Get("action") == "raw" {
			w.Write([]byte(p))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := ArchWikiURL
	ArchWikiURL = srv.URL
	defer func() { ArchWikiURL = old }()
	s := archWikiSource{}
	d, err := s.Lookup(context.Background(), "tar")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Archiving and compression", "## Archiving", "file archiver, e.g. _tar_, tar: `tar -xf`."} {
		if !strings.Contains(d.Markdown, want) {
			t.Fatalf("missing %q in:\n%s", want, d.Markdown)
		}
	}
	if strings.Contains(d.Markdown, "Category") {
		t.Fatalf("category kept:\n%s", d.Markdown)
	}
	if _, err := s.Lookup(context.Background(), "No such page"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("missing page: %v", err)
	}
	items, _ := s.List(context.Background())
	if len(items) == 0 {
		t.Fatalf("fetched pages should be listed")
	}
}

func TestArchWikiOffline(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Pacman.html"), []byte("<html><head><title>x</title></head><body><h1>pacman</h1><p>The &amp; manager</p><script>bad()</script></body></html>"), 0o644)
	s := archWikiSource{dir: dir}
	if s.Remote() {
		t.Fatal("offline docs are local")
	}
	d, err := s.Lookup(context.Background(), "pacman")
	if err != nil || !strings.Contains(d.Markdown, "The & manager") || strings.Contains(d.Markdown, "bad()") {
		t.Fatalf("offline: %+v %v", d, err)
	}
	if _, err := s.Lookup(context.Background(), "Nope"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("offline missing: %v", err)
	}
}

func TestCheatLookup(t *testing.T) {
	t.Setenv("INTERLACE_DOC_CACHE", t.TempDir())
	t.Setenv("INTERLACE_OFFLINE", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tar" && r.URL.RawQuery == "T" {
			w.Write([]byte("# tar\ntar xf a.tar\n"))
			return
		}
		w.Write([]byte("Unknown topic.\n"))
	}))
	defer srv.Close()
	old := CheatURL
	CheatURL = srv.URL
	defer func() { CheatURL = old }()
	d, err := cheatSource{}.Lookup(context.Background(), "tar")
	if err != nil || !strings.Contains(d.Markdown, "tar xf a.tar") {
		t.Fatalf("cheat: %+v %v", d, err)
	}
	if _, err := (cheatSource{}).Lookup(context.Background(), "zzzz"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("unknown: %v", err)
	}
}

// cheat.sh sends its HTML page to clients it does not take for curl.
func TestCheatHTML(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INTERLACE_DOC_CACHE", dir)
	t.Setenv("INTERLACE_OFFLINE", "")
	const page = "<html>\n<head><title>cheat.sh/x</title></head><option>x</option></html>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web" || !strings.Contains(r.UserAgent(), "curl"):
			w.Write([]byte(page))
		case r.URL.Path == "/:list":
			w.Write([]byte(":help\ntar\n"))
		default:
			w.Write([]byte("# wtf\nwtf IMO\n"))
		}
	}))
	defer srv.Close()
	old := CheatURL
	CheatURL = srv.URL
	defer func() { CheatURL = old }()
	ctx := context.Background()

	if _, err := (cheatSource{}).Lookup(ctx, "web"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("html answer: %v", err)
	}
	if _, err := os.Stat(cachePath("cheat", "web")); err == nil {
		t.Fatal("html answer was cached")
	}
	// Pages cached by older versions are fetched again, never served.
	for _, key := range []string{"wtf", ":list"} {
		if err := os.MkdirAll(filepath.Join(dir, "cheat"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath("cheat", key), []byte("<!DOCTYPE html>\n"+page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("INTERLACE_OFFLINE", "1")
	if _, err := (cheatSource{}).Lookup(ctx, "wtf"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("offline cached html: %v", err)
	}
	t.Setenv("INTERLACE_OFFLINE", "")
	if d, err := (cheatSource{}).Lookup(ctx, "wtf"); err != nil || !strings.Contains(d.Markdown, "wtf IMO") {
		t.Fatalf("cached html: %+v %v", d, err)
	}
	if items, err := (cheatSource{}).List(ctx); err != nil || len(items) != 1 || items[0].ID != "tar" {
		t.Fatalf("list: %+v %v", items, err)
	}
}

func TestTldrLookup(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "common"), 0o755)
	os.WriteFile(filepath.Join(dir, "common", "git-commit.md"), []byte("# git commit\n\n> Commit.\n"), 0o644)
	s := tldrSource{dir: dir}
	if d, err := s.Lookup(context.Background(), "Git Commit"); err != nil || !strings.Contains(d.Markdown, "Commit.") {
		t.Fatalf("tldr: %+v %v", d, err)
	}
	if _, err := s.Lookup(context.Background(), "../etc"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("path escape: %v", err)
	}
	if _, err := s.Lookup(context.Background(), "nope"); !errors.Is(err, ErrNoPage) {
		t.Fatalf("missing with a cache must not fetch: %v", err)
	}
	// Without a cache the page comes from TldrURL.
	t.Setenv("INTERLACE_DOC_CACHE", t.TempDir())
	t.Setenv("INTERLACE_OFFLINE", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/linux/ip.md" {
			w.Write([]byte("# ip\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := TldrURL
	TldrURL = srv.URL
	defer func() { TldrURL = old }()
	if !(tldrSource{}).Remote() {
		t.Fatal("no cache = remote")
	}
	if d, err := (tldrSource{}).Lookup(context.Background(), "ip"); err != nil || d.Markdown != "# ip\n" {
		if p := tldrPlatforms()[1]; p == "linux" {
			t.Fatalf("fetch: %+v %v", d, err)
		}
	}
}

func TestManName(t *testing.T) {
	for in, want := range map[string][2]string{"ls(1)": {"1", "ls"}, "3 printf": {"3", "printf"}, "tar": {"", "tar"}, "git-commit": {"", "git-commit"}} {
		if s, p := manName(in); s != want[0] || p != want[1] {
			t.Errorf("manName(%q) = %q %q", in, s, p)
		}
	}
	if s := manSection("/usr/share/man/man1/tar.1.gz"); s != "1" {
		t.Errorf("section %q", s)
	}
}

func TestManInfoLookupLive(t *testing.T) {
	if _, err := exec.LookPath("man"); err == nil {
		if _, err := (manSource{}).Lookup(context.Background(), "zz-no-such-page-zz"); !errors.Is(err, ErrNoPage) {
			t.Errorf("man missing: %v", err)
		}
	}
	if _, err := exec.LookPath("info"); err == nil {
		if _, err := (infoSource{}).Lookup(context.Background(), "zz-no-such-page-zz"); !errors.Is(err, ErrNoPage) {
			t.Errorf("info missing: %v", err)
		}
	}
}

func TestInfoDirLine(t *testing.T) {
	m := infoDirLine.FindStringSubmatch("* Tar: (tar).                   Making tape (or disk) archives.")
	if m == nil || m[1] != "Tar" || m[2] != "tar" || m[4] != "Making tape (or disk) archives." {
		t.Fatalf("%q", m)
	}
	m = infoDirLine.FindStringSubmatch("* ls: (coreutils)ls invocation.  List directory contents.")
	if m == nil || m[2] != "coreutils" || strings.TrimSpace(m[3]) != "ls invocation" {
		t.Fatalf("%q", m)
	}
}
