// Package pipeline holds the long, unattended jobs that sit on top of the
// engine and the documentation readers: Docs reads everything about a topic
// and has an agent write every documentation format from it, Locales
// translates a whole message catalog.
//
// Both work the same way: code gathers the inputs and checks the outputs, an
// AI only fills the gap in between. A job is finished when the checks pass,
// not when the AI says so; what fails goes back to it with the reasons. The
// workspace is a fixed directory under the data directory, so running the
// same command again goes on where the last run ended.
package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
	"github.com/Szmelc-INC/Interlace/internal/history"
	"github.com/Szmelc-INC/Interlace/internal/i18n"
	"github.com/Szmelc-INC/Interlace/internal/provider"
)

// Dir is the root of the workspaces. Like the wiki it is Interlace's own
// data, so writing there is allowed under every policy.
func Dir() string { return filepath.Join(config.DataDir(), "deep") }

// CommonLanguages is what the language "all" stands for.
var CommonLanguages = []string{"cs", "de", "es", "fi", "fr", "it", "ja", "ko", "nl", "pl", "pt", "ru", "sk", "sv", "tr", "uk", "zh"}

var langCode = regexp.MustCompile(`^[a-z]{2,3}([_-][A-Za-z0-9]{2,8})?$`)

// Languages expands "all", removes duplicates and rejects anything that is
// not a language code (codes become file names).
func Languages(in []string) ([]string, error) {
	var out []string
	for _, l := range in {
		l = strings.TrimSpace(l)
		add := []string{l}
		if l == "all" {
			add = CommonLanguages
		} else if !langCode.MatchString(l) {
			return nil, fmt.Errorf("%q is not a language code (want pl, de, pt_BR, … or all)", l)
		}
		for _, a := range add {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// languageName is what the AI is told: "Polish", "Portuguese (pt_BR)".
func languageName(code string) string {
	n := i18n.Name(code)
	if n != code && len(code) > 3 {
		n += " (" + code + ")"
	}
	return n
}

// record adds a pipeline run to the history like any other job.
func record(e *engine.Engine, r history.Record, start time.Time, err error) {
	if e.History == nil {
		return
	}
	r.Group, r.Provider, r.Elapsed = "write", e.Provider.Name(), time.Since(start)
	if err != nil {
		r.Error = err.Error()
	}
	_, _ = e.History.Append(r)
}

// note reports progress through the same events agents and chains use.
func note(on provider.OnEvent, ok bool, step, text string) {
	if on != nil {
		on(provider.Event{Time: time.Now(), Type: "note", Step: step, OK: ok, Text: text})
	}
}

// writeFile replaces path atomically.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".interlace-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
