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
	"strconv"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/compose"
)

// Theme holds UI colors (see `interlace config`).
type Theme struct {
	Accent     string `json:"accent"`
	AccentText string `json:"accent_text"`
	Danger     string `json:"danger"`
	DangerText string `json:"danger_text"`
	Secondary  string `json:"secondary"`
	Highlight  string `json:"highlight"`
	Background string `json:"background"`
	Surface    string `json:"surface"`
	Raised     string `json:"raised"`
	Line       string `json:"line"`
}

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

	// Sources lists the files that were read, for `interlace config`.
	Sources []string `json:"-"`
}

// DefaultTheme is the dark palette.
func DefaultTheme() Theme {
	return Theme{
		Accent: "#105c5c", AccentText: "#1f8a8a", Danger: "#750f0f", DangerText: "#b83a3a",
		Secondary: "#c0c0c0", Highlight: "#7fffd4", Background: "#0b0b0b", Surface: "#131313",
		Raised: "#1b1b1b", Line: "#262626",
	}
}

// Default returns built-in defaults.
func Default() Config {
	return Config{
		Provider: "wrapi", Policy: "read", MaxChars: compose.DefaultMaxChars,
		TimeoutSec: 180, Theme: DefaultTheme(),
	}
}

// Dir is the user config directory.
func Dir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "interlace")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "interlace")
}

// DataDir is the user data directory (wiki, caches).
func DataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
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
	for _, f := range []string{path, filepath.Join(ProjectDir(cwd), "config.json")} {
		if err := c.merge(f); err != nil {
			return c, err
		}
	}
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
	// Decode over the current values so unset keys keep them.
	if err := json.Unmarshal(data, c); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	c.Sources = append(c.Sources, path)
	return nil
}

func (c *Config) env() {
	str := map[string]*string{
		"INTERLACE_PROVIDER": &c.Provider, "INTERLACE_URL": &c.URL, "INTERLACE_TOKEN": &c.Token,
		"INTERLACE_DRIVER": &c.Driver, "INTERLACE_MODEL": &c.Model, "INTERLACE_POLICY": &c.Policy,
	}
	for k, p := range str {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			*p = v
		}
	}
	if v, err := strconv.Atoi(os.Getenv("INTERLACE_MAX_CHARS")); err == nil && v > 0 {
		c.MaxChars = v
	}
	if v, err := strconv.Atoi(os.Getenv("INTERLACE_TIMEOUT")); err == nil && v > 0 {
		c.TimeoutSec = v
	}
	if v := os.Getenv("INTERLACE_SKILLS"); v != "" {
		c.SkillDirs = append(c.SkillDirs, filepath.SplitList(v)...)
	}
}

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
