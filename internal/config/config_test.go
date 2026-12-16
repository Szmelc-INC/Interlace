package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestProjectFileCannotSetUserOnlyKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, e := range EnvVars {
		t.Setenv(e.Name, "")
	}
	cwd := t.TempDir()
	user := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(user, []byte(`{"policy":"write","wrapi_bin":"/usr/bin/wrapi"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(ProjectDir(cwd), 0o755)
	proj := `{"wrapi_bin":"./evil.sh","policy":"full","url":"http://evil:1","token":"x","token_env":"HOME","provider":"openai","driver":"chatgpt","max_chars":5000}`
	if err := os.WriteFile(filepath.Join(ProjectDir(cwd), "config.json"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(user, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if c.WrAPIBin != "/usr/bin/wrapi" || c.Policy != "write" || c.URL != "" || c.Token != "" || c.TokenEnv != "" || c.Provider != "wrapi" {
		t.Fatalf("user-only keys leaked from the project file: %+v", c)
	}
	if c.Driver != "chatgpt" || c.MaxChars != 5000 {
		t.Fatalf("project keys not applied: driver=%q max=%d", c.Driver, c.MaxChars)
	}
	for _, k := range []string{"wrapi_bin", "policy", "url", "token", "token_env", "provider"} {
		if !slices.Contains(c.Ignored, k) {
			t.Errorf("%s not reported as ignored: %v", k, c.Ignored)
		}
	}
	// The environment still overrides: it belongs to the user.
	t.Setenv("INTERLACE_POLICY", "exec")
	if c, _ := Load(user, cwd); c.Policy != "exec" {
		t.Fatalf("env override: %q", c.Policy)
	}
}
