package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Action is one rebindable TUI action. Desc is English text, translated
// where it is shown.
type Action struct {
	Name string
	Keys []string
	Desc string
}

// Actions lists the TUI actions in the order the help shows them. ctrl+c
// always quits as well, so a broken keymap cannot trap anyone. Keys of one
// character, left and right act only while the input line is empty.
var Actions = []Action{
	{"view.chat", []string{"f2", "alt+1"}, "Chat: ask about the target"},
	{"view.library", []string{"f3", "alt+2"}, "Library: history, wiki pages, skills, recipes"},
	{"view.settings", []string{"f4", "alt+3"}, "Settings: configuration, keys, environment, language"},
	{"submit", []string{"enter"}, "run the recipe · open (Library) · pick (palette)"},
	{"palette", []string{"ctrl+p", "tab"}, "command palette"},
	{"help", []string{"f1", "?"}, "this help"},
	{"cancel", []string{"esc"}, "close overlay / back / cancel the request"},
	{"quit", []string{"ctrl+c"}, "cancel the request, quit when idle"},
	{"up", []string{"up", "ctrl+k"}, "previous item · scroll up a line"},
	{"down", []string{"down", "ctrl+j"}, "next item · scroll down a line"},
	{"top", []string{"home"}, "first item"},
	{"bottom", []string{"end"}, "last item"},
	{"scroll.up", []string{"pgup", "ctrl+u"}, "scroll the answer up a page"},
	{"scroll.down", []string{"pgdown", "ctrl+d"}, "scroll the answer down a page"},
	{"source.prev", []string{"ctrl+left", "left"}, "previous Library source"},
	{"source.next", []string{"ctrl+right", "right"}, "next Library source"},
	{"use", []string{"ctrl+o"}, "use the Library item in Chat"},
}

// DefaultKeys returns a fresh copy of the default keymap.
func DefaultKeys() map[string][]string {
	m := make(map[string][]string, len(Actions))
	for _, a := range Actions {
		m[a.Name] = slices.Clone(a.Keys)
	}
	return m
}

var presets = map[string]Theme{
	// The house palette: teal accent, red danger, aquamarine highlight,
	// neutral greys.
	"dark": {Accent: "#105c5c", AccentText: "#1f8a8a", Danger: "#750f0f", DangerText: "#b83a3a",
		Secondary: "#c0c0c0", Highlight: "#7fffd4", Background: "#0b0b0b", Surface: "#131313",
		Raised: "#1b1b1b", Line: "#262626"},
	// Brighter text and lines for weak screens or sunlight.
	"contrast": {Accent: "#137070", AccentText: "#3fb8b8", Danger: "#8f1414", DangerText: "#e05555",
		Secondary: "#e6e6e6", Highlight: "#7fffd4", Background: "#000000", Surface: "#0b0b0b",
		Raised: "#1b1b1b", Line: "#4a4a4a"},
	// Greys only; danger keeps its red.
	"mono": {Accent: "#3a3a3a", AccentText: "#d0d0d0", Danger: "#750f0f", DangerText: "#b83a3a",
		Secondary: "#a0a0a0", Highlight: "#e0e0e0", Background: "#0b0b0b", Surface: "#131313",
		Raised: "#1b1b1b", Line: "#262626"},
}

// Preset returns a named palette.
func Preset(name string) (Theme, bool) {
	t, ok := presets[name]
	t.Preset = name
	return t, ok
}

// PresetNames lists the palettes.
func PresetNames() []string {
	var n []string
	for k := range presets {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// fillTheme gives colors a file left empty the preset's (or dark's) value.
func (c *Config) fillTheme() {
	base, ok := Preset(c.Theme.Preset)
	if !ok {
		base = DefaultTheme()
	}
	v, b := reflect.ValueOf(&c.Theme).Elem(), reflect.ValueOf(base)
	for i := range v.NumField() {
		if f := v.Field(i); f.String() == "" {
			f.SetString(b.Field(i).String())
		}
	}
}

// Keys lists every settable key, dotted (theme.accent, keys.palette).
func Keys() []string {
	var out []string
	t := reflect.TypeOf(Config{})
	for i := range t.NumField() {
		f := t.Field(i)
		name := jsonName(f)
		if name == "" {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Struct:
			for j := range f.Type.NumField() {
				if n := jsonName(f.Type.Field(j)); n != "" {
					out = append(out, name+"."+n)
				}
			}
		case reflect.Map:
			for _, a := range Actions {
				out = append(out, name+"."+a.Name)
			}
		default:
			out = append(out, name)
		}
	}
	return out
}

func jsonName(f reflect.StructField) string {
	tag := f.Tag.Get("json")
	if tag == "-" || !f.IsExported() {
		return ""
	}
	if n, _, _ := strings.Cut(tag, ","); n != "" {
		return n
	}
	return ""
}

// leaf finds the Go type behind a dotted key. A key has one dot at most
// after the top-level name, except keymap actions, which may contain dots.
func leaf(key string) (reflect.Type, []string, error) {
	top, rest, nested := strings.Cut(key, ".")
	t := reflect.TypeOf(Config{})
	for i := range t.NumField() {
		f := t.Field(i)
		if jsonName(f) != top {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Struct:
			if !nested {
				break
			}
			for j := range f.Type.NumField() {
				if jsonName(f.Type.Field(j)) == rest {
					return f.Type.Field(j).Type, []string{top, rest}, nil
				}
			}
		case reflect.Map:
			if !nested {
				break
			}
			for _, a := range Actions {
				if a.Name == rest {
					return f.Type.Elem(), []string{top, rest}, nil
				}
			}
		default:
			if !nested {
				return f.Type, []string{top}, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("unknown key %q (see `interlace config keys`)", key)
}

// parse turns text into a value of type t. Strings are literal; lists take
// a JSON array or comma-separated items.
func parse(t reflect.Type, raw string) (any, error) {
	switch t.Kind() {
	case reflect.String:
		return raw, nil
	case reflect.Int:
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("want a number: %q", raw)
		}
		return n, nil
	case reflect.Bool:
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("want true or false: %q", raw)
		}
		return b, nil
	case reflect.Slice:
		var l []string
		if strings.HasPrefix(strings.TrimSpace(raw), "[") {
			if err := json.Unmarshal([]byte(raw), &l); err != nil {
				return nil, fmt.Errorf("want a JSON list of strings: %w", err)
			}
			return l, nil
		}
		l = []string{}
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				l = append(l, s)
			}
		}
		return l, nil
	}
	return nil, fmt.Errorf("cannot set a %s", t.Kind())
}

// Get returns the value of a dotted key (or a whole section) in c, which
// the caller should have redacted.
func Get(c Config, key string) (any, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	top, rest, nested := strings.Cut(key, ".")
	v, ok := m[top]
	if ok && nested {
		sub, isMap := v.(map[string]any)
		v, ok = sub[rest]
		ok = ok && isMap
	}
	if !ok {
		if _, _, err := leaf(key); err != nil {
			return nil, err
		}
		return nil, nil // known but empty (omitted)
	}
	return v, nil
}

// readRaw reads a config file as generic JSON; a missing file is empty.
func readRaw(file string) (map[string]any, error) {
	m := map[string]any{}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return m, nil
}

// Set writes key=raw into the config file (never the effective config,
// which may hold a token from the environment). project refuses the
// user-only keys.
func Set(file, key, raw string, project bool) error {
	t, path, err := leaf(key)
	if err != nil {
		return err
	}
	if project && slices.Contains(UserOnly, path[0]) {
		return fmt.Errorf("%q can only be set in the user config", path[0])
	}
	v, err := parse(t, raw)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	m, err := readRaw(file)
	if err != nil {
		return err
	}
	if len(path) == 1 {
		m[path[0]] = v
	} else {
		sub, _ := m[path[0]].(map[string]any)
		if sub == nil {
			sub = map[string]any{}
		}
		sub[path[1]] = v
		m[path[0]] = sub
	}
	return write(file, m)
}

// Unset removes key from the config file, so the value falls back to the
// lower layers.
func Unset(file, key string) error {
	_, path, err := leaf(key)
	if err != nil {
		return err
	}
	m, err := readRaw(file)
	if err != nil {
		return err
	}
	if len(path) == 1 {
		delete(m, path[0])
	} else if sub, ok := m[path[0]].(map[string]any); ok {
		delete(sub, path[1])
		if len(sub) == 0 {
			delete(m, path[0])
		}
	}
	return write(file, m)
}

// Init writes a starting config file: the defaults for the user file
// (theme by preset, so changing the preset later recolors), an empty
// object for a project file. An existing file is kept unless force.
func Init(file string, project, force bool) error {
	if _, err := os.Stat(file); err == nil && !force {
		return fmt.Errorf("%s exists (use --force to overwrite)", file)
	}
	m := map[string]any{}
	if !project {
		data, err := json.Marshal(Default())
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &m); err != nil {
			return err
		}
		m["theme"] = map[string]any{"preset": "dark"}
	}
	return write(file, m)
}

// Check reports whether file loads, the way Load would read it.
func Check(file string) error {
	c := Default()
	return c.merge(file)
}

// write validates m as a config file and replaces file atomically (0600:
// the file may hold a token).
func write(file string, m map[string]any) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	c := Default()
	if err := c.mergeData(data); err != nil {
		return fmt.Errorf("refusing to write an invalid config: %w", err)
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// EditorCommand opens file in $VISUAL, then $EDITOR, then vi (notepad on
// Windows); the value is split on spaces ("code -w").
func EditorCommand(file string) *exec.Cmd {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	f := strings.Fields(ed)
	if len(f) == 0 {
		f = []string{"vi"}
		if runtime.GOOS == "windows" {
			f = []string{"notepad"}
		}
	}
	c := exec.Command(f[0], append(f[1:], file)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c
}
