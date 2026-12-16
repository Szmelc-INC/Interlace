// Package compose turns a recipe, a target and its skills into the three
// parts of a provider request: role, context and task. It is pure: no I/O.
package compose

import (
	"fmt"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/recipe"
	"github.com/Szmelc-INC/Interlace/internal/skill"
	"github.com/Szmelc-INC/Interlace/internal/target"
)

// DefaultMaxChars bounds the context; web chats reject very long prompts.
const DefaultMaxChars = 12000

// Base is the role every request starts from.
const Base = `You are Interlace, an expert assistant that helps people understand, use, configure, debug and develop software, tools and configs.
- Ground every claim in the supplied context; say plainly when something is not in it.
- Never invent commands, flags, files, APIs or versions.
- Give exact, copy-pasteable commands; warn before anything destructive.
- Never reveal or request secrets.
- Be concise and structured (Markdown).`

// Prompt is the composed request.
type Prompt struct {
	Role      string   `json:"role"`
	Context   string   `json:"context"`
	Task      string   `json:"task"`
	Skills    []string `json:"skills,omitempty"`
	Docs      []string `json:"docs,omitempty"`
	Chars     int      `json:"chars"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Input is everything Build needs.
type Input struct {
	Recipe   recipe.Recipe
	Target   target.Target
	Skills   []skill.Match
	Question string
	MaxChars int
	// Language, when set, is the language answers are written in
	// ("Polish", "pl", …).
	Language string
}

// Build composes the prompt within MaxChars of context.
func Build(in Input) Prompt {
	max := in.MaxChars
	if max <= 0 {
		max = DefaultMaxChars
	}
	p := Prompt{
		Role: Base + language(in.Language) + "\n\n## Task type: " + in.Recipe.Name + "\n" + in.Recipe.Instructions,
		Task: in.Recipe.TaskText(in.Target.Name, string(in.Target.Kind), in.Target.Input, in.Question),
	}
	var b strings.Builder
	b.WriteString(facts(in.Target))
	left := func() int { return max - b.Len() }

	if len(in.Skills) > 0 && left() > 400 {
		b.WriteString("\n## Skills\n")
		budget := left() * 2 / 5
		n := min(len(in.Skills), 3)
		per := budget / n
		for _, m := range in.Skills[:n] {
			if per < 200 {
				break
			}
			b.WriteString("\n" + m.Skill.Compact(per, in.Recipe.Focus...) + "\n")
			p.Skills = append(p.Skills, m.Skill.Name)
		}
	}
	if len(in.Target.Docs) > 0 && left() > 300 {
		b.WriteString("\n## Documents\n")
		for _, d := range in.Target.Docs {
			head := "\n### " + d.Source + "\n"
			room := left() - len(head) - 20
			if room < 200 {
				p.Truncated = true
				break
			}
			text := d.Text
			if len(text) > room {
				text, _ = cut(text, room)
				text, p.Truncated = text+"\n…[truncated]", true
			} else if d.Truncated {
				text += "\n…[truncated]"
				p.Truncated = true
			}
			b.WriteString(head + text + "\n")
			p.Docs = append(p.Docs, d.Source)
		}
	}
	p.Context = strings.TrimSpace(b.String())
	p.Chars = len(p.Role) + len(p.Context) + len(p.Task)
	return p
}

func facts(t target.Target) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Target\n- Name: %s\n- Kind: %s\n", t.Name, t.Kind)
	if t.Path != "" {
		fmt.Fprintf(&b, "- Path: %s\n", t.Path)
	}
	if len(t.Languages) > 0 {
		fmt.Fprintf(&b, "- Languages: %s\n", strings.Join(t.Languages, ", "))
	}
	if len(t.Markers) > 0 {
		fmt.Fprintf(&b, "- Markers: %s\n", strings.Join(t.Markers, ", "))
	}
	if t.FileCount > 0 {
		fmt.Fprintf(&b, "- Files: %d", t.FileCount)
		if top := topLevel(t.Files, 25); top != "" {
			fmt.Fprintf(&b, " (top level: %s)", top)
		}
		b.WriteString("\n")
	}
	for _, n := range t.Notes {
		fmt.Fprintf(&b, "- Note: %s\n", n)
	}
	return b.String()
}

// topLevel lists distinct first path elements, directories with a slash.
func topLevel(files []string, limit int) string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		f = strings.ReplaceAll(f, "\\", "/")
		name := f
		if i := strings.IndexByte(f, '/'); i >= 0 {
			name = f[:i+1]
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		if len(out) >= limit {
			out = append(out, "…")
			break
		}
	}
	return strings.Join(out, " ")
}

func cut(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n], true
}

// language adds the answer-language rule to the role. Code, commands, file
// names and quoted output stay as they are.
func language(l string) string {
	if l = strings.TrimSpace(l); l == "" {
		return ""
	}
	return "\n- Write the answer in " + l + "; keep code, commands, flags, paths and quoted output unchanged."
}
