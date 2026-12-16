package skill

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/target"
)

//go:embed builtin/*.md
var builtinFS embed.FS

// Store holds skills by name. Later layers override earlier ones.
type Store struct {
	byName map[string]Skill
	// Warnings collects skills that failed to load; loading never aborts.
	Warnings []string
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{byName: map[string]Skill{}} }

// Load builds a store from the built-in skills and then each directory in
// order (user dirs first, project dirs last). Missing directories are fine.
func Load(dirs map[string][]string) *Store {
	st := NewStore()
	st.LoadFS(builtinFS, "builtin", "builtin")
	for _, layer := range []string{"user", "project"} {
		for _, d := range dirs[layer] {
			st.LoadDir(d, layer)
		}
	}
	return st
}

// Add inserts or replaces a skill.
func (st *Store) Add(s Skill) { st.byName[s.Name] = s }

// Get returns a skill by name.
func (st *Store) Get(name string) (Skill, bool) {
	s, ok := st.byName[name]
	return s, ok
}

// All returns every skill sorted by name.
func (st *Store) All() []Skill {
	out := make([]Skill, 0, len(st.byName))
	for _, s := range st.byName {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LoadDir loads NAME.md files and NAME/SKILL.md directories from dir.
func (st *Store) LoadDir(dir, layer string) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return
	}
	st.LoadFS(os.DirFS(dir), ".", layer)
	// Report real paths rather than DirFS-relative ones.
	for n, s := range st.byName {
		if s.Layer == layer && !filepath.IsAbs(s.Source) && !strings.HasPrefix(s.Source, "builtin") {
			s.Source = filepath.Join(dir, s.Source)
			st.byName[n] = s
		}
	}
}

// LoadFS loads skills from root inside fsys.
func (st *Store) LoadFS(fsys fs.FS, root, layer string) {
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		st.Warnings = append(st.Warnings, fmt.Sprintf("%s: %v", root, err))
		return
	}
	for _, e := range entries {
		var file, fallback string
		switch {
		case e.IsDir():
			file, fallback = path.Join(root, e.Name(), "SKILL.md"), e.Name()
		case strings.EqualFold(path.Ext(e.Name()), ".md") && !strings.EqualFold(e.Name(), "README.md"):
			file, fallback = path.Join(root, e.Name()), strings.TrimSuffix(e.Name(), path.Ext(e.Name()))
		default:
			continue
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			if !e.IsDir() {
				st.Warnings = append(st.Warnings, fmt.Sprintf("%s: %v", file, err))
			}
			continue
		}
		s, err := Parse(data, fallback, file)
		if err != nil {
			st.Warnings = append(st.Warnings, err.Error())
			continue
		}
		s.Layer = layer
		st.Add(s)
	}
}

// Match is a skill chosen for a target, with why.
type Match struct {
	Skill   Skill    `json:"skill"`
	Score   int      `json:"score"`
	Reasons []string `json:"reasons"`
}

// Select scores every skill against the target and returns matches, best
// first. Named skills (from --skill) are always included at the top.
func (st *Store) Select(t target.Target, named []string) ([]Match, error) {
	var out []Match
	seen := map[string]bool{}
	for _, n := range named {
		s, ok := st.Get(n)
		if !ok {
			return nil, fmt.Errorf("no skill named %q (see `interlace skills`)", n)
		}
		out = append(out, Match{Skill: s, Score: 1000, Reasons: []string{"requested"}})
		seen[n] = true
	}
	var scored []Match
	for _, s := range st.All() {
		if seen[s.Name] {
			continue
		}
		if m, ok := score(s, t); ok {
			scored = append(scored, m)
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].Skill.Priority() > scored[j].Skill.Priority()
	})
	return append(out, scored...), nil
}

func score(s Skill, t target.Target) (Match, bool) {
	m := Match{Skill: s}
	if kinds := s.List("match-kinds"); len(kinds) > 0 {
		ok := false
		for _, k := range kinds {
			ok = ok || strings.EqualFold(k, string(t.Kind))
		}
		if !ok {
			return m, false
		}
	}
	if p, ok := globMatch(s.List("match-names"), t.Name); ok {
		m.Score += 60
		m.Reasons = append(m.Reasons, "name "+p)
	}
	for _, mk := range s.List("match-markers") {
		for _, tm := range t.Markers {
			if strings.EqualFold(mk, tm) {
				m.Score += 25
				m.Reasons = append(m.Reasons, "marker "+tm)
			}
		}
	}
	if pats := s.List("match-files"); len(pats) > 0 {
		hits := 0
		for _, f := range t.Files {
			if p, ok := globMatch(pats, filepath.Base(f)); ok {
				if hits == 0 {
					m.Reasons = append(m.Reasons, "file "+p)
				}
				hits++
			}
		}
		if hits > 0 {
			m.Score += 15 + min(hits, 5)
		}
	}
	for _, l := range s.List("match-languages") {
		for _, tl := range t.Languages {
			if strings.EqualFold(l, tl) {
				m.Score += 10
				m.Reasons = append(m.Reasons, "language "+tl)
			}
		}
	}
	return m, m.Score > 0
}
