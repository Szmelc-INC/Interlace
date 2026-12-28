package target

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func init() { Register(10, fsDetector{}) }

// fsDetector handles existing directories and files.
type fsDetector struct{}

func (fsDetector) Name() string { return "fs" }

func (fsDetector) Detect(ctx context.Context, input string, o Options) (Target, bool, error) {
	path := expandHome(input)
	info, err := os.Stat(path)
	if err != nil {
		return Target{}, false, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Target{}, false, err
	}
	t := Target{Name: filepath.Base(abs), Path: abs}
	if !info.IsDir() {
		t.Kind = KindFile
		t.Languages = addUnique(nil, languageFor(abs))
		t.Markers = addUnique(nil, markerFor(strings.ToLower(filepath.Base(abs))))
		if secret(filepath.Base(abs)) {
			t.Notes = append(t.Notes, "file looks like a secret; content not read")
		} else if d, ok := readDoc(abs, filepath.Base(abs), o.MaxDocBytes*2); ok {
			t.Docs = append(t.Docs, d)
		}
		return t, true, nil
	}
	t.Kind = KindDir
	return t, true, scanDir(ctx, &t, o)
}

var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, "node_modules": true, "vendor": true,
	"dist": true, "build": true, "target": true, ".cache": true, "__pycache__": true,
	".venv": true, "venv": true, ".direnv": true, "result": true, ".claude": true,
}

// docRank orders files worth reading; lower is read first. Root files beat
// nested ones of the same rank.
var docRank = map[string]int{
	"readme.md": 0, "readme": 0, "readme.rst": 0, "readme.txt": 0,
	"skill.md": 1, "llms.txt": 1, "agents.md": 1, "design.md": 2, "claude.md": 2,
	"go.mod": 3, "cargo.toml": 3, "package.json": 3, "pyproject.toml": 3,
	"flake.nix": 4, "pkgbuild": 4, "makefile": 4, "justfile": 4, "dockerfile": 4,
	"compose.yaml": 4, "docker-compose.yml": 4, "openapi.yaml": 4, "openapi.json": 4,
	"configuration.nix": 4, "meson.build": 4, "cmakelists.txt": 4,
}

func scanDir(ctx context.Context, t *Target, o Options) error {
	type cand struct {
		rel   string
		rank  int
		depth int
	}
	var cands []cand
	langs := map[string]int{}
	err := filepath.WalkDir(t.Path, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if p != t.Path && (skipDirs[e.Name()] || strings.HasPrefix(e.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(t.Path, p)
		depth := strings.Count(rel, string(filepath.Separator))
		lower := strings.ToLower(e.Name())
		t.FileCount++
		if len(t.Files) < o.MaxFiles {
			t.Files = append(t.Files, rel)
		}
		if l := languageFor(lower); l != "" {
			langs[l]++
		}
		if depth <= 1 {
			t.Markers = addUnique(t.Markers, markerFor(lower))
		}
		if r, ok := docRank[lower]; ok && depth <= 2 && !secret(lower) {
			cands = append(cands, cand{rel, r, depth})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if t.FileCount > len(t.Files) {
		t.Notes = append(t.Notes, "file list truncated")
	}
	type lc struct {
		l string
		n int
	}
	var ls []lc
	for l, n := range langs {
		ls = append(ls, lc{l, n})
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i].n > ls[j].n || ls[i].n == ls[j].n && ls[i].l < ls[j].l })
	for _, x := range ls {
		t.Languages = append(t.Languages, x.l)
	}
	sort.Strings(t.Markers)
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].depth != cands[j].depth {
			return cands[i].depth < cands[j].depth
		}
		return cands[i].rank < cands[j].rank
	})
	for _, c := range cands {
		if len(t.Docs) >= o.MaxDocs {
			break
		}
		if d, ok := readDoc(filepath.Join(t.Path, c.rel), c.rel, o.MaxDocBytes); ok {
			t.Docs = append(t.Docs, d)
		}
	}
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// Secret reports whether any part of a relative path looks like it holds
// credentials (secrets/prod.txt too); such files are never read for an AI.
func Secret(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if secret(part) {
			return true
		}
	}
	return false
}

func secret(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, ".env") || strings.Contains(n, "secret") ||
		strings.Contains(n, "credential") || strings.Contains(n, "token") ||
		strings.Contains(n, "password") || strings.Contains(n, "passwd") ||
		strings.HasPrefix(n, "id_rsa") || strings.HasPrefix(n, "id_ed25519") ||
		strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".key") ||
		strings.HasSuffix(n, ".p12") || strings.HasSuffix(n, ".pfx") || strings.HasSuffix(n, ".kdbx")
}

func markerFor(name string) string {
	switch name {
	case "go.mod":
		return "go-module"
	case "cargo.toml":
		return "cargo"
	case "package.json":
		return "npm"
	case "pyproject.toml", "requirements.txt", "setup.py":
		return "python-project"
	case "makefile", "justfile", "meson.build", "cmakelists.txt":
		return "build-script"
	case "dockerfile", "compose.yaml", "docker-compose.yml":
		return "container"
	case "flake.nix", "default.nix", "configuration.nix":
		return "nix"
	case "pkgbuild":
		return "pkgbuild"
	case "skill.md":
		return "agent-skill"
	case "agents.md", "claude.md", "gemini.md":
		return "agent-instructions"
	case "openapi.yaml", "openapi.json":
		return "openapi"
	case ".github":
		return "github"
	}
	return ""
}

func languageFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go":
		return "go"
	case ".rs":
		return "rust"
	case ".py":
		return "python"
	case ".js", ".mjs", ".cjs", ".jsx":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".hpp", ".cxx":
		return "c++"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".nix":
		return "nix"
	case ".lua":
		return "lua"
	case ".java":
		return "java"
	case ".kt":
		return "kotlin"
	case ".rb":
		return "ruby"
	case ".php":
		return "php"
	case ".zig":
		return "zig"
	}
	return ""
}
