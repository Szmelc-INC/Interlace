package i18n

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestPackKeysExist keeps the built-in packs in step with the code: every
// translated key must still be a string literal somewhere in the sources,
// or the English text changed and the translation silently stopped
// applying. Untranslated i18n.T literals are logged (go test -v).
func TestPackKeysExist(t *testing.T) {
	lits := map[string]bool{}
	var calls []string
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
				if s, err := strconv.Unquote(bl.Value); err == nil {
					lits[s] = true
				}
			}
			if ce, ok := n.(*ast.CallExpr); ok {
				if se, ok := ce.Fun.(*ast.SelectorExpr); ok && se.Sel.Name == "T" && len(ce.Args) > 0 {
					if bl, ok := ce.Args[0].(*ast.BasicLit); ok {
						if s, err := strconv.Unquote(bl.Value); err == nil {
							calls = append(calls, s)
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ents, _ := builtin.ReadDir("locales")
	for _, e := range ents {
		data, _ := builtin.ReadFile("locales/" + e.Name())
		cat := map[string]string{}
		if err := json.Unmarshal(data, &cat); err != nil {
			t.Fatal(err)
		}
		for k := range cat {
			if !lits[k] {
				t.Errorf("%s: key no longer in the sources (English text changed?): %q", e.Name(), k)
			}
		}
		for _, c := range calls {
			if _, ok := cat[c]; !ok {
				t.Logf("%s: untranslated: %q", e.Name(), c)
			}
		}
	}
}
