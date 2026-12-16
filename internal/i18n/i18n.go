// Package i18n translates user-facing text.
//
// Keys are the English text itself (gettext style), so an untranslated
// string falls back to English with no catalog entry at all, and new code
// only has to wrap its strings in T. A locale pack is a flat JSON object
// {"English text": "translation"}; packs are embedded (locales/<lang>.json)
// and can be added or overridden by users in <config dir>/locales/<lang>.json.
// Translations may contain fmt verbs matching the English ones.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

//go:embed locales/*.json
var builtin embed.FS

var (
	mu      sync.RWMutex
	lang    = "en"
	catalog = map[string]string{}
)

// Normalize turns "pl_PL.UTF-8", "pl-PL" or "PL" into "pl"; "C" and
// "POSIX" become "en".
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexAny(s, "_-"); i >= 0 {
		s = s[:i]
	}
	if s == "" || s == "c" || s == "posix" {
		return "en"
	}
	return s
}

// Detect picks the language: the configured one, else INTERLACE_LANG,
// LC_ALL, LC_MESSAGES, LANG, else English.
func Detect(configured string) string {
	for _, v := range []string{configured, os.Getenv("INTERLACE_LANG"), os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")} {
		if strings.TrimSpace(v) != "" {
			return Normalize(v)
		}
	}
	return "en"
}

// Load makes l the current language: the embedded pack, then the user pack
// in userDir/<l>.json on top. A missing pack leaves English; a broken user
// pack is reported but the embedded one stays in use.
func Load(l, userDir string) error {
	l = Normalize(l)
	cat := map[string]string{}
	if data, err := builtin.ReadFile("locales/" + l + ".json"); err == nil {
		if err := json.Unmarshal(data, &cat); err != nil {
			return fmt.Errorf("built-in locale %s: %w", l, err)
		}
	}
	var uerr error
	if userDir != "" {
		p := filepath.Join(userDir, l+".json")
		if data, err := os.ReadFile(p); err == nil {
			user := map[string]string{}
			if err := json.Unmarshal(data, &user); err != nil {
				uerr = fmt.Errorf("locale pack %s: %w", p, err)
			}
			for k, v := range user {
				cat[k] = v
			}
		}
	}
	mu.Lock()
	lang, catalog = l, cat
	mu.Unlock()
	return uerr
}

// Lang is the current language.
func Lang() string {
	mu.RLock()
	defer mu.RUnlock()
	return lang
}

// T translates s and, with args, formats it like fmt.Sprintf.
func T(s string, args ...any) string {
	mu.RLock()
	if t, ok := catalog[s]; ok && t != "" {
		s = t
	}
	mu.RUnlock()
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Pack describes an available locale pack.
type Pack struct {
	Lang    string `json:"lang"`
	Source  string `json:"source"` // built-in or the user file
	Entries int    `json:"entries"`
}

// Available lists English plus every embedded and user pack.
func Available(userDir string) []Pack {
	seen := map[string]Pack{"en": {Lang: "en", Source: "built-in"}}
	if ents, err := builtin.ReadDir("locales"); err == nil {
		for _, e := range ents {
			l := strings.TrimSuffix(e.Name(), ".json")
			data, _ := builtin.ReadFile("locales/" + e.Name())
			seen[l] = Pack{Lang: l, Source: "built-in", Entries: count(data)}
		}
	}
	if userDir != "" {
		if ents, err := os.ReadDir(userDir); err == nil {
			for _, e := range ents {
				if !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				p := filepath.Join(userDir, e.Name())
				data, _ := os.ReadFile(p)
				seen[strings.TrimSuffix(e.Name(), ".json")] = Pack{Lang: strings.TrimSuffix(e.Name(), ".json"), Source: p, Entries: count(data)}
			}
		}
	}
	out := make([]Pack, 0, len(seen))
	for _, p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Lang < out[j].Lang })
	return out
}

func count(data []byte) int {
	m := map[string]string{}
	_ = json.Unmarshal(data, &m)
	return len(m)
}

var names = map[string]string{
	"en": "English", "pl": "Polish", "de": "German", "fr": "French", "es": "Spanish", "it": "Italian",
	"pt": "Portuguese", "nl": "Dutch", "cs": "Czech", "sk": "Slovak", "uk": "Ukrainian", "ru": "Russian",
	"ja": "Japanese", "zh": "Chinese", "ko": "Korean", "tr": "Turkish", "sv": "Swedish", "fi": "Finnish",
}

// Name returns the English name of a language code ("pl" → "Polish"), or
// the input when it is not a known code.
func Name(code string) string {
	if n, ok := names[Normalize(code)]; ok && len(strings.TrimSpace(code)) <= 5 {
		return n
	}
	return strings.TrimSpace(code)
}

// AnswerLanguage resolves the answer_language setting: "" stays "", "auto"
// follows the UI language (English needs no rule), codes become names.
func AnswerLanguage(setting string) string {
	switch s := strings.TrimSpace(setting); {
	case s == "":
		return ""
	case strings.EqualFold(s, "auto"):
		if Lang() == "en" {
			return ""
		}
		return Name(Lang())
	default:
		return Name(s)
	}
}
