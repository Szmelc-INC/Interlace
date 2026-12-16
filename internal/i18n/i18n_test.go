package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDetect(t *testing.T) {
	for in, want := range map[string]string{"pl_PL.UTF-8": "pl", "pl-PL": "pl", "PL": "pl", "C": "en", "": "en", "de_DE@euro": "de"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	t.Setenv("INTERLACE_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "pl_PL.UTF-8")
	if got := Detect(""); got != "pl" {
		t.Errorf("Detect from LANG = %q", got)
	}
	if got := Detect("en"); got != "en" {
		t.Errorf("configured wins: %q", got)
	}
}

func TestLoadAndFallback(t *testing.T) {
	dir := t.TempDir()
	key := "Environment variables"
	if err := os.WriteFile(filepath.Join(dir, "pl.json"), []byte(`{"hello %s": "cześć %s"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Load("pl", dir); err != nil {
		t.Fatal(err)
	}
	defer Load("en", "")
	if T(key) != "Zmienne środowiskowe" {
		t.Errorf("built-in pl: %q", T(key))
	}
	if T("hello %s", "x") != "cześć x" {
		t.Errorf("user pack + format: %q", T("hello %s", "x"))
	}
	if T("untranslated") != "untranslated" {
		t.Error("fallback to English")
	}
	if Lang() != "pl" {
		t.Error("lang")
	}
	found := false
	for _, p := range Available(dir) {
		found = found || (p.Lang == "pl" && p.Source != "built-in")
	}
	if !found {
		t.Error("user pack not listed")
	}
	if err := os.WriteFile(filepath.Join(dir, "de.json"), []byte(`{broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Load("de", dir); err == nil {
		t.Error("broken user pack not reported")
	}
	if T(key) != key {
		t.Error("unknown language must fall back to English")
	}
}
