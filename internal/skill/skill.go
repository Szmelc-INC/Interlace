// Package skill loads and selects skills: compact Markdown documents that
// teach an agent about a thing.
//
// The file format is the Agent Skills SKILL.md (YAML frontmatter with name
// and description, Markdown body), so every Interlace skill also works in
// Claude Code, Codex and other harnesses. Interlace-specific hints live in
// metadata as plain strings, which the standard allows:
//
//	---
//	name: wrapi
//	description: What it is and when to use it.
//	metadata:
//	  match-names: wrapi            # target names (comma-separated globs)
//	  match-files: "go.mod, *.nix"  # file names in the target
//	  match-markers: go-module      # markers from target detection
//	  match-kinds: dir, binary      # target kinds
//	  priority: "50"                # tie-breaker, higher first
//	---
//
// A skill is a file NAME.md or a directory NAME/SKILL.md.
package skill

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Skill is one parsed skill.
type Skill struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	Body          string            `json:"-"`
	Source        string            `json:"source"`
	Layer         string            `json:"layer"` // builtin | user | project
}

type frontmatter struct {
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	License       string         `yaml:"license"`
	Compatibility string         `yaml:"compatibility"`
	Metadata      map[string]any `yaml:"metadata"`
}

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Parse reads a SKILL.md document. fallback names a skill without a name.
func Parse(data []byte, fallback, source string) (Skill, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	s := Skill{Source: source, Name: fallback}
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			return s, fmt.Errorf("%s: frontmatter is not closed", source)
		}
		var fm frontmatter
		if err := yaml.Unmarshal([]byte(text[4:4+end]), &fm); err != nil {
			return s, fmt.Errorf("%s: frontmatter: %w", source, err)
		}
		rest := text[4+end+4:]
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			rest = rest[i+1:]
		} else {
			rest = ""
		}
		text = rest
		if fm.Name != "" {
			s.Name = fm.Name
		}
		s.Description, s.License, s.Compatibility = fm.Description, fm.License, fm.Compatibility
		s.Metadata = map[string]string{}
		for k, v := range fm.Metadata {
			s.Metadata[k] = flatten(v)
		}
	}
	s.Name = strings.TrimSpace(s.Name)
	s.Body = strings.TrimSpace(text)
	if !nameRE.MatchString(s.Name) {
		return s, fmt.Errorf("%s: invalid skill name %q (lowercase letters, digits and single hyphens)", source, s.Name)
	}
	if strings.TrimSpace(s.Description) == "" {
		s.Description = firstLine(s.Body)
	}
	return s, nil
}

// flatten turns a YAML list or scalar into a comma-separated string, so
// skills written either way load the same.
func flatten(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, fmt.Sprint(e))
		}
		return strings.Join(parts, ", ")
	default:
		return fmt.Sprint(x)
	}
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(l, "# "))
		if l != "" {
			return l
		}
	}
	return ""
}

// List returns a comma-separated metadata value as a list.
func (s Skill) List(key string) []string {
	var out []string
	for _, p := range strings.Split(s.Metadata[key], ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Priority is the metadata priority (default 0).
func (s Skill) Priority() int {
	n, _ := strconv.Atoi(strings.TrimSpace(s.Metadata["priority"]))
	return n
}

// Markdown renders the skill back to a SKILL.md document.
func (s Skill) Markdown() string {
	fm := map[string]any{"name": s.Name, "description": s.Description}
	if s.License != "" {
		fm["license"] = s.License
	}
	if s.Compatibility != "" {
		fm["compatibility"] = s.Compatibility
	}
	if len(s.Metadata) > 0 {
		fm["metadata"] = s.Metadata
	}
	head, _ := yaml.Marshal(fm)
	return "---\n" + string(head) + "---\n\n" + s.Body + "\n"
}

// Compact renders the skill within max bytes for a prompt. Sections whose
// heading contains one of focus are kept first; the rest fill what is left.
func (s Skill) Compact(max int, focus ...string) string {
	head := "### Skill: " + s.Name + "\n" + s.Description + "\n"
	if max <= len(head) {
		return clip(head, max)
	}
	budget := max - len(head)
	secs := sections(s.Body)
	var first, rest []string
	for _, sec := range secs {
		h := strings.ToLower(firstLine(sec))
		hit := false
		for _, f := range focus {
			if f != "" && strings.Contains(h, strings.ToLower(f)) {
				hit = true
				break
			}
		}
		if hit {
			first = append(first, sec)
		} else {
			rest = append(rest, sec)
		}
	}
	var b strings.Builder
	b.WriteString(head)
	for _, sec := range append(first, rest...) {
		if budget <= 0 {
			break
		}
		part := "\n" + sec + "\n"
		if len(part) > budget {
			if budget < 80 {
				break // a stub of a section helps nobody
			}
			part = clip(part, budget-2) + "…\n"
		}
		b.WriteString(part)
		budget -= len(part)
	}
	return strings.TrimSpace(b.String())
}

// sections splits Markdown at level-2 headings; text before the first one
// is its own section.
func sections(body string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			out = append(out, t)
		}
		cur.Reset()
	}
	inFence := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(l, "## ") {
			flush()
		}
		cur.WriteString(l + "\n")
	}
	flush()
	return out
}

func clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}

// globMatch matches name against a comma list of case-insensitive globs.
func globMatch(patterns []string, name string) (string, bool) {
	name = strings.ToLower(name)
	for _, p := range patterns {
		if ok, _ := path.Match(strings.ToLower(p), name); ok {
			return p, true
		}
	}
	return "", false
}
