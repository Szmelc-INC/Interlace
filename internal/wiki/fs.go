package wiki

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/target"
)

// FS is a Store on the local filesystem with the layout in the package doc.
type FS struct {
	Root string
	mu   sync.Mutex // serializes index read-modify-write within a process
}

var _ Store = (*FS)(nil)

// Open returns the store rooted at root; nothing is created until Put.
func Open(root string) *FS { return &FS{Root: root} }

// Path is the absolute path of a file relative to the wiki root.
func (f *FS) Path(rel string) string { return filepath.Join(f.Root, filepath.FromSlash(rel)) }

// Slug names a target's directory: the lowercase name with anything outside
// [a-z0-9-] replaced by '-', plus a short hash of the absolute path for
// directories and files.
func Slug(t target.Target) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(t.Name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimLeft(b.String(), "-") // keep trailing: g++ must not become g
	if s == "" {
		s = "target"
	}
	if t.Kind == target.KindBinary {
		return s
	}
	p := t.Path
	if p == "" {
		p = t.Input
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	sum := sha1.Sum([]byte(p))
	return s + "-" + hex.EncodeToString(sum[:])[:6]
}

// validName rejects anything that could escape the wiki root.
func validName(kind, s string) error {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, ".") || strings.ContainsAny(s, `/\`+"\x00") {
		return fmt.Errorf("invalid wiki %s %q", kind, s)
	}
	return nil
}

// Put stores content as <slug>/<recipe>.md, moving a previous version to
// history/, writes target.json when e.TargetInfo is set and updates the index.
func (f *FS) Put(e Entry, content string) (Entry, error) {
	if err := validName("slug", e.Slug); err != nil {
		return e, err
	}
	if err := validName("recipe", e.Recipe); err != nil {
		return e, err
	}
	dir := filepath.Join(f.Root, e.Slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return e, err
	}
	page := filepath.Join(dir, e.Recipe+".md")
	if err := archive(dir, e.Recipe, page); err != nil {
		return e, err
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if err := writeAtomic(page, []byte(content)); err != nil {
		return e, err
	}
	if e.TargetInfo != nil {
		data, err := json.MarshalIndent(e.TargetInfo, "", "  ")
		if err != nil {
			return e, err
		}
		if err := writeAtomic(filepath.Join(dir, "target.json"), append(data, '\n')); err != nil {
			return e, err
		}
	}
	e.File = e.Slug + "/" + e.Recipe + ".md"
	if e.Updated.IsZero() {
		e.Updated = time.Now().UTC().Truncate(time.Second)
	}
	e.TargetInfo = nil
	return e, f.index(e)
}

// archive moves an existing page to history/<recipe>-<unix>[-N].md.
func archive(dir, recipe, page string) error {
	fi, err := os.Stat(page)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	hist := filepath.Join(dir, "history")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		return err
	}
	base := recipe + "-" + strconv.FormatInt(fi.ModTime().Unix(), 10)
	dst := filepath.Join(hist, base+".md")
	for n := 1; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dst = filepath.Join(hist, base+"-"+strconv.Itoa(n)+".md")
	}
	return os.Rename(page, dst)
}

// index replaces the entry for e.Slug+e.Recipe and rewrites index.json.
func (f *FS) index(e Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	all, err := f.List()
	if err != nil {
		return err
	}
	out := all[:0]
	for _, x := range all {
		if x.Slug != e.Slug || x.Recipe != e.Recipe {
			out = append(out, x)
		}
	}
	out = append(out, e)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slug != out[j].Slug {
			return out[i].Slug < out[j].Slug
		}
		return out[i].Recipe < out[j].Recipe
	})
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(f.Root, "index.json"), append(data, '\n'))
}

// Get returns a page and its index entry.
func (f *FS) Get(slug, recipe string) (string, Entry, error) {
	if err := validName("slug", slug); err != nil {
		return "", Entry{}, err
	}
	if err := validName("recipe", recipe); err != nil {
		return "", Entry{}, err
	}
	all, err := f.List()
	if err != nil {
		return "", Entry{}, err
	}
	e := Entry{Slug: slug, Recipe: recipe, File: slug + "/" + recipe + ".md"}
	for _, x := range all {
		if x.Slug == slug && x.Recipe == recipe {
			e = x
			break
		}
	}
	data, err := os.ReadFile(f.Path(e.File))
	if errors.Is(err, fs.ErrNotExist) {
		return "", e, fmt.Errorf("no wiki page %s/%s: %w", slug, recipe, fs.ErrNotExist)
	}
	return string(data), e, err
}

// List returns the index, sorted by slug and recipe; empty when there is none.
func (f *FS) List() ([]Entry, error) {
	data, err := os.ReadFile(filepath.Join(f.Root, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("wiki index: %w", err)
	}
	return out, nil
}

// writeAtomic writes data to a temp file in the same directory and renames it.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}
