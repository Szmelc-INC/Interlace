// Package config loads Interlace settings: defaults, then the user file
// ($XDG_CONFIG_HOME/interlace/config.json), then the project file
// (.interlace/config.json in the working directory), then INTERLACE_*
// environment variables, then command-line flags (applied by the caller).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/compose"
)

// Theme holds UI colors (see `interlace config`). Preset names the palette
// the colors start from (see Presets); colors set in the same or a later
// file override it.
type Theme struct {
	Preset     string `json:"preset,omitempty"`
	Accent     string `json:"accent,omitempty"`
	AccentText string `json:"accent_text,omitempty"`
	Danger     string `json:"danger,omitempty"`
	DangerText string `json:"danger_text,omitempty"`
	Secondary  string `json:"secondary,omitempty"`
	Highlight  string `json:"highlight,omitempty"`
	Background string `json:"background,omitempty"`
	Surface    string `json:"surface,omitempty"`
	Raised     string `json:"raised,omitempty"`
	Line       string `json:"line,omitempty"`
}

// Layout sizes the TUI panes.
type Layout struct {
	// LibrarySide is the width of the Library source column.
	LibrarySide int `json:"library_side"`
	// LibraryListPct is the list's share (percent) of the rest.
	LibraryListPct int `json:"library_list_pct"`
	// WideMin is the terminal width from which the Library shows columns.
	WideMin int `json:"wide_min"`
}

// DefaultLayout returns the built-in pane sizes.
func DefaultLayout() Layout { return Layout{LibrarySide: 16, LibraryListPct: 40, WideMin: 100} }

// Config is the effective configuration.
type Config struct {
	Provider   string `json:"provider"`
	URL        string `json:"url,omitempty"`
	Token      string `json:"token,omitempty"`
	TokenEnv   string `json:"token_env,omitempty"`
	Driver     string `json:"driver,omitempty"`
	Model      string `json:"model,omitempty"`
	Policy     string `json:"policy"`
	MaxChars   int    `json:"max_chars"`
	TimeoutSec int    `json:"timeout_sec"`
	// SkillDirs are extra user skill directories.
	SkillDirs []string `json:"skill_dirs,omitempty"`
	Theme     Theme    `json:"theme"`
	// Locale is the UI language (en, pl, …); "" follows INTERLACE_LANG,
	// LC_ALL, LC_MESSAGES and LANG.
	Locale string `json:"locale,omitempty"`
	// History records every job in DataDir()/history.jsonl.
	History bool `json:"history"`
	// WrAPIBin is the wrapi program used for chains, agents and prompts.
	WrAPIBin string `json:"wrapi_bin,omitempty"`
	// AnswerLanguage is the language AI answers are written in: a name or
	// code ("Polish", "pl"), "auto" for the UI language, "" for no rule.
	AnswerLanguage string `json:"answer_language,omitempty"`
	// Keys maps TUI actions (see Actions) to keys; a file sets only the
	// actions it rebinds, the others keep their defaults.
	Keys   map[string][]string `json:"keys"`
	Layout Layout              `json:"layout"`

	// Sources lists the files that were read, for `interlace config`.
	Sources []string `json:"-"`
	// Ignored lists user-only keys a project file tried to set.
	Ignored []string `json:"-"`
}

// DefaultTheme is the dark palette.
func DefaultTheme() Theme {
	t, _ := Preset("dark")
	return t
}

// Default returns built-in defaults.
func Default() Config {
	return Config{
		Provider: "wrapi", Policy: "read", MaxChars: compose.DefaultMaxChars,
		TimeoutSec: 180, Theme: DefaultTheme(), History: true, WrAPIBin: "wrapi",
		Keys: DefaultKeys(), Layout: DefaultLayout(),
	}
}

// Dir is the user config directory: $XDG_CONFIG_HOME/interlace, else
// ~/.config/interlace, on Windows %AppData%\interlace.
func Dir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "interlace")
	}
	if d, err := os.UserConfigDir(); err == nil && runtime.GOOS == "windows" {
		return filepath.Join(d, "interlace")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "interlace")
}

// DataDir is the user data directory (wiki, history): $XDG_DATA_HOME/interlace,
// else ~/.local/share/interlace, on Windows %LocalAppData%\interlace.
func DataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "interlace")
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" && runtime.GOOS == "windows" {
		return filepath.Join(d, "interlace")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share", "interlace")
}

// UserFile is the user config file path.
func UserFile() string { return filepath.Join(Dir(), "config.json") }

// ProjectDir is the per-project directory under cwd.
func ProjectDir(cwd string) string { return filepath.Join(cwd, ".interlace") }

// Load reads the layered configuration. path overrides the user file.
func Load(path, cwd string) (Config, error) {
	c := Default()
	if path == "" {
		path = UserFile()
	}
	if err := c.merge(path); err != nil {
		return c, err
	}
	// A project file comes with the code in the working directory, which
	// may be anyone's: it must not choose what runs, where requests and
	// tokens go, or how much an agent may do.
	trusted := c
	if err := c.merge(filepath.Join(ProjectDir(cwd), "config.json")); err != nil {
		return c, err
	}
	c.Ignored = c.restoreUserOnly(trusted)
	c.normalize()
	c.env()
	if c.Token == "" && c.TokenEnv != "" {
		c.Token = os.Getenv(c.TokenEnv)
	}
	return c, nil
}

func (c *Config) merge(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := c.mergeData(data); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	c.Sources = append(c.Sources, path)
	return nil
}

// mergeData decodes one file over the current values, so unset keys keep
// them. A theme preset in the file replaces the palette first; colors in
// the same file then apply on top.
func (c *Config) mergeData(data []byte) error {
	var peek struct {
		Theme struct {
			Preset *string `json:"preset"`
		} `json:"theme"`
	}
	if err := json.Unmarshal(data, &peek); err != nil {
		return err
	}
	if p := peek.Theme.Preset; p != nil {
		t, ok := Preset(*p)
		if !ok {
			return fmt.Errorf("unknown theme preset %q (%s)", *p, strings.Join(PresetNames(), ", "))
		}
		c.Theme = t
	}
	if c.Keys == nil {
		c.Keys = DefaultKeys()
	}
	return json.Unmarshal(data, c)
}

// normalize replaces sizes a file left unusable with the defaults.
func (c *Config) normalize() {
	c.fillTheme()
	if c.Keys == nil { // "keys": null
		c.Keys = DefaultKeys()
	}
	d := DefaultLayout()
	if c.Layout.LibrarySide < 0 {
		c.Layout.LibrarySide = d.LibrarySide
	}
	if p := c.Layout.LibraryListPct; p < 10 || p > 90 {
		c.Layout.LibraryListPct = d.LibraryListPct
	}
	if c.Layout.WideMin <= 0 {
		c.Layout.WideMin = d.WideMin
	}
}

// EnvVar is one environment variable Interlace reads. EnvVars is the single
// list behind config loading, `interlace env` and the docs.
type EnvVar struct {
	Name string `json:"name"`
	Key  string `json:"key,omitempty"` // config key it overrides
	Desc string `json:"desc"`
	set  func(c *Config, v string)
}

func str(dst func(*Config) *string) func(*Config, string) {
	return func(c *Config, v string) { *dst(c) = v }
}

func posInt(dst func(*Config) *int) func(*Config, string) {
	return func(c *Config, v string) {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			*dst(c) = n
		}
	}
}

// EnvVars lists the variables in the order they are documented.
var EnvVars = []EnvVar{
	{"INTERLACE_PROVIDER", "provider", "AI provider (wrapi, szmelc-router, openai, ollama, dry)", str(func(c *Config) *string { return &c.Provider })},
	{"INTERLACE_URL", "url", "provider base URL", str(func(c *Config) *string { return &c.URL })},
	{"INTERLACE_TOKEN", "token", "provider API token", str(func(c *Config) *string { return &c.Token })},
	{"INTERLACE_DRIVER", "driver", "WrAPI driver (site) or pool", str(func(c *Config) *string { return &c.Driver })},
	{"INTERLACE_MODEL", "model", "model for OpenAI-compatible providers", str(func(c *Config) *string { return &c.Model })},
	{"INTERLACE_POLICY", "policy", "permission level: read, write, exec, full", str(func(c *Config) *string { return &c.Policy })},
	{"INTERLACE_MAX_CHARS", "max_chars", "context budget in characters", posInt(func(c *Config) *int { return &c.MaxChars })},
	{"INTERLACE_TIMEOUT", "timeout_sec", "provider timeout in seconds", posInt(func(c *Config) *int { return &c.TimeoutSec })},
	{"INTERLACE_SKILLS", "skill_dirs", "extra skill directories (a path list, like PATH)", func(c *Config, v string) {
		c.SkillDirs = append(c.SkillDirs, filepath.SplitList(v)...)
	}},
	{"INTERLACE_LANG", "locale", "UI language (en, pl, …); else LC_ALL, LC_MESSAGES, LANG", str(func(c *Config) *string { return &c.Locale })},
	{"INTERLACE_HISTORY", "history", "record jobs in the history (1/0, true/false)", func(c *Config, v string) {
		if b, err := strconv.ParseBool(v); err == nil {
			c.History = b
		}
	}},
	{"INTERLACE_ANSWER_LANG", "answer_language", "language of AI answers (Polish, pl, auto = UI language)", str(func(c *Config) *string { return &c.AnswerLanguage })},
	{"INTERLACE_WRAPI_BIN", "wrapi_bin", "wrapi program for chains, agents and prompts", str(func(c *Config) *string { return &c.WrAPIBin })},
	{"INTERLACE_OFFLINE", "", "doc readers: online ones (cheat.sh, Arch wiki) serve only their cache (1/0)", nil},
	{"INTERLACE_DOC_CACHE", "", "doc readers: cache directory (default <user cache>/interlace/doc)", nil},
	{"TLDR_CACHE_DIR", "", "doc readers: tldr pages directory (else the tealdeer/tldr/tlrc cache)", nil},
	{"ARCH_WIKI_DIR", "", "doc readers: offline Arch wiki HTML (default /usr/share/doc/arch-wiki/html/en)", nil},
	{"NO_COLOR", "", "disable colors when set", nil},
	{"XDG_CONFIG_HOME", "", "config root (default ~/.config, on Windows %AppData%)", nil},
	{"XDG_DATA_HOME", "", "data root: wiki, history (default ~/.local/share, on Windows %LocalAppData%)", nil},
}

func (c *Config) env() {
	for _, e := range EnvVars {
		if e.set == nil {
			continue
		}
		if v, ok := os.LookupEnv(e.Name); ok && v != "" {
			e.set(c, v)
		}
	}
}

// HistoryFile is where jobs are recorded.
func HistoryFile() string { return filepath.Join(DataDir(), "history.jsonl") }

// SkillDirs returns skill directories by layer.
func (c Config) SkillLayers(cwd string) map[string][]string {
	return map[string][]string{
		"user":    append([]string{filepath.Join(Dir(), "skills")}, c.SkillDirs...),
		"project": {filepath.Join(ProjectDir(cwd), "skills")},
	}
}

// Redacted returns a copy safe to print.
func (c Config) Redacted() Config {
	if c.Token != "" {
		c.Token = strings.Repeat("*", 8)
	}
	return c
}

// UserOnly are the keys a project file (.interlace/config.json) may not
// set: the program Interlace runs, where requests and tokens go, and the
// permission level.
var UserOnly = []string{"wrapi_bin", "url", "token", "token_env", "policy", "provider"}

// restoreUserOnly puts back the user-only values of trusted and returns the
// keys the project file changed.
func (c *Config) restoreUserOnly(trusted Config) []string {
	var changed []string
	for _, f := range []struct {
		key      string
		dst, src *string
	}{
		{"wrapi_bin", &c.WrAPIBin, &trusted.WrAPIBin},
		{"url", &c.URL, &trusted.URL},
		{"token", &c.Token, &trusted.Token},
		{"token_env", &c.TokenEnv, &trusted.TokenEnv},
		{"policy", &c.Policy, &trusted.Policy},
		{"provider", &c.Provider, &trusted.Provider},
	} {
		if *f.dst != *f.src {
			changed = append(changed, f.key)
			*f.dst = *f.src
		}
	}
	return changed
}
