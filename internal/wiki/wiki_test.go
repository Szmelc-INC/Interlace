package wiki

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/target"
)

func TestSlug(t *testing.T) {
	a := t.TempDir()
	srcA, srcB := filepath.Join(a, "one", "src"), filepath.Join(a, "two", "src")
	sa := Slug(target.Target{Name: "src", Kind: target.KindDir, Path: srcA})
	sb := Slug(target.Target{Name: "src", Kind: target.KindDir, Path: srcB})
	if sa == sb || !strings.HasPrefix(sa, "src-") || len(sa) != len("src-")+6 {
		t.Fatalf("two src dirs: %q %q", sa, sb)
	}
	if again := Slug(target.Target{Name: "src", Kind: target.KindDir, Path: srcA}); again != sa {
		t.Fatalf("slug not stable: %q vs %q", again, sa)
	}
	if s := Slug(target.Target{Name: "Rsync", Kind: target.KindBinary, Path: "/usr/bin/rsync"}); s != "rsync" {
		t.Fatalf("binary slug: %q", s)
	}
	if s := Slug(target.Target{Name: "My Project.v2", Kind: target.KindFile, Path: "/x"}); !strings.HasPrefix(s, "my-project-v2-") {
		t.Fatalf("file slug: %q", s)
	}
	if g, gpp := Slug(target.Target{Name: "g", Kind: target.KindBinary}), Slug(target.Target{Name: "g++", Kind: target.KindBinary}); g == gpp {
		t.Fatalf("g and g++ collide: %q", g)
	}
	if s := Slug(target.Target{Name: "!!!", Kind: target.KindBinary}); s != "target" {
		t.Fatalf("empty slug fallback: %q", s)
	}
}

func TestPutGetListHistory(t *testing.T) {
	w := Open(t.TempDir())
	if all, err := w.List(); err != nil || all == nil || len(all) != 0 {
		t.Fatalf("empty list: %v %v", all, err)
	}
	tg := target.Target{Name: "demo", Kind: target.KindDir, Path: "/tmp/demo"}
	slug := Slug(tg)
	e, err := w.Put(Entry{Slug: slug, Target: "demo", Kind: "dir", Recipe: "explain", TargetInfo: &tg}, "# v1")
	if err != nil {
		t.Fatal(err)
	}
	if e.File != slug+"/explain.md" || e.Updated.IsZero() || e.TargetInfo != nil {
		t.Fatalf("returned entry: %+v", e)
	}
	var back target.Target
	data, err := os.ReadFile(filepath.Join(w.Root, slug, "target.json"))
	if err != nil || json.Unmarshal(data, &back) != nil || back.Path != "/tmp/demo" {
		t.Fatalf("target.json: %v %s", err, data)
	}
	if _, err := w.Put(Entry{Slug: slug, Target: "demo", Recipe: "explain"}, "# v2"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Put(Entry{Slug: slug, Target: "demo", Recipe: "explain"}, "# v3"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Put(Entry{Slug: "aaa", Target: "a", Recipe: "tldr"}, "a"); err != nil {
		t.Fatal(err)
	}
	text, got, err := w.Get(slug, "explain")
	if err != nil || text != "# v3\n" || got.Target != "demo" {
		t.Fatalf("get: %q %+v %v", text, got, err)
	}
	hist, _ := filepath.Glob(filepath.Join(w.Root, slug, "history", "explain-*.md"))
	if len(hist) != 2 {
		t.Fatalf("history: want 2 versions (same-second writes must not collide), got %v", hist)
	}
	all, err := w.List()
	if err != nil || len(all) != 2 || all[0].Slug != "aaa" || all[1].Recipe != "explain" {
		t.Fatalf("list should hold one sorted entry per slug+recipe: %+v %v", all, err)
	}
	if _, _, err := w.Get(slug, "usage"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing page: %v", err)
	}
	for _, bad := range [][2]string{{"../x", "explain"}, {slug, "../../etc/passwd"}, {"", "x"}, {".hidden", "x"}} {
		if _, err := w.Put(Entry{Slug: bad[0], Recipe: bad[1]}, "x"); err == nil {
			t.Errorf("Put %q/%q should fail", bad[0], bad[1])
		}
		if _, _, err := w.Get(bad[0], bad[1]); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Get %q/%q should be rejected, got %v", bad[0], bad[1], err)
		}
	}
}

func TestIndexAtomic(t *testing.T) {
	w := Open(t.TempDir())
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.Put(Entry{Slug: "s", Recipe: "r" + string(rune('a'+i))}, "x"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	all, err := w.List()
	if err != nil || len(all) != 20 {
		t.Fatalf("index after concurrent puts: %d entries, %v", len(all), err)
	}
	left, _ := filepath.Glob(filepath.Join(w.Root, ".tmp-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}
