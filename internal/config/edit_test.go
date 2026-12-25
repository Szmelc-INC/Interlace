package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func isolated(t *testing.T) (user, cwd string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, e := range EnvVars {
		if e.set != nil {
			t.Setenv(e.Name, "")
		}
	}
	return UserFile(), t.TempDir()
}

func TestDefaultsIndependent(t *testing.T) {
	a, b := Default(), Default()
	a.Keys["palette"] = []string{"x"}
	if b.Keys["palette"][0] != "ctrl+p" {
		t.Fatal("Default() instances share the keymap")
	}
}

func TestKeysMergeAndSet(t *testing.T) {
	user, cwd := isolated(t)
	if err := Set(user, "keys.palette", "ctrl+space, f9", false); err != nil {
		t.Fatal(err)
	}
	c, err := Load("", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Keys["palette"], []string{"ctrl+space", "f9"}) {
		t.Fatalf("palette = %v", c.Keys["palette"])
	}
	if !slices.Equal(c.Keys["help"], []string{"f1", "?"}) {
		t.Fatalf("other actions lost their defaults: help = %v", c.Keys["help"])
	}
	if err := Unset(user, "keys.palette"); err != nil {
		t.Fatal(err)
	}
	c, _ = Load("", cwd)
	if c.Keys["palette"][0] != "ctrl+p" {
		t.Fatalf("unset did not restore the default: %v", c.Keys["palette"])
	}
}

func TestPresetLayers(t *testing.T) {
	user, cwd := isolated(t)
	if err := Set(user, "theme.preset", "mono", false); err != nil {
		t.Fatal(err)
	}
	if err := Set(user, "theme.accent", "#000001", false); err != nil {
		t.Fatal(err)
	}
	c, _ := Load("", cwd)
	mono, _ := Preset("mono")
	if c.Theme.Accent != "#000001" || c.Theme.Line != mono.Line || c.Theme.AccentText != mono.AccentText {
		t.Fatalf("same file: color must win over the preset: %+v", c.Theme)
	}
	// A later layer switching the preset recolors everything.
	proj := filepath.Join(ProjectDir(cwd), "config.json")
	if err := Set(proj, "theme.preset", "contrast", true); err != nil {
		t.Fatal(err)
	}
	c, _ = Load("", cwd)
	hc, _ := Preset("contrast")
	if c.Theme.Accent != hc.Accent {
		t.Fatalf("later preset should win: %+v", c.Theme)
	}
	if err := Set(user, "theme.preset", "purple", false); err == nil {
		t.Fatal("unknown preset accepted")
	}
}

func TestSetRejects(t *testing.T) {
	user, cwd := isolated(t)
	for _, kv := range [][2]string{{"nope", "1"}, {"max_chars", "many"}, {"history", "maybe"},
		{"keys.nope", "x"}, {"theme", "x"}, {"theme.nope", "x"}} {
		if err := Set(user, kv[0], kv[1], false); err == nil {
			t.Errorf("Set(%s=%s) accepted", kv[0], kv[1])
		}
	}
	proj := filepath.Join(ProjectDir(cwd), "config.json")
	for _, k := range UserOnly {
		if err := Set(proj, k, "x", true); err == nil {
			t.Errorf("project Set(%s) accepted", k)
		}
	}
	if _, err := os.Stat(user); err == nil {
		t.Error("a rejected Set wrote the file")
	}
}

func TestSetKeepsSecretsOut(t *testing.T) {
	user, cwd := isolated(t)
	t.Setenv("SECRET_TOK", "s3cret")
	if err := Set(user, "token_env", "SECRET_TOK", false); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load("", cwd); c.Token != "s3cret" {
		t.Fatal("token_env not read")
	}
	if err := Set(user, "max_chars", "1234", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(user)
	if strings.Contains(string(data), "s3cret") {
		t.Fatalf("token leaked into the file:\n%s", data)
	}
	if fi, _ := os.Stat(user); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if v, _ := Get(Default(), "keys.view.chat"); v == nil {
		t.Fatal("Get of a dotted action")
	}
}

func TestInit(t *testing.T) {
	user, cwd := isolated(t)
	if err := Init(user, false, false); err != nil {
		t.Fatal(err)
	}
	if err := Init(user, false, false); err == nil {
		t.Fatal("Init overwrote without --force")
	}
	if err := Set(user, "theme.preset", "mono", false); err != nil {
		t.Fatal(err)
	}
	c, err := Load("", cwd)
	if err != nil {
		t.Fatal(err)
	}
	mono, _ := Preset("mono")
	if c.Theme.Accent != mono.Accent {
		t.Fatal("init pinned the colors; the preset should recolor")
	}
	if err := Check(user); err != nil {
		t.Fatal(err)
	}
	for _, k := range Keys() {
		if _, _, err := leaf(k); err != nil {
			t.Error(err)
		}
	}
}

func TestNullKeys(t *testing.T) {
	_, cwd := isolated(t)
	proj := filepath.Join(ProjectDir(cwd), "config.json")
	os.MkdirAll(filepath.Dir(proj), 0o700)
	os.WriteFile(proj, []byte(`{"keys": null}`), 0o600)
	if c, _ := Load("", cwd); len(c.Keys["palette"]) == 0 {
		t.Fatal(`"keys": null wiped the keymap`)
	}
}
