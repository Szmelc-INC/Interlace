package recipe

import "github.com/Szmelc-INC/Interlace/internal/policy"

func init() {
	for _, r := range []Recipe{
		{
			Name: "ask", Summary: "Answer a question about the target", Question: "required",
			Instructions: "Answer the question directly and concretely, citing the context you rely on.",
			Task:         "{{question}}", Output: Answer, Ready: true,
		},
		{
			Name: "explain", Summary: "Explain what the target is and how it works", Question: "optional",
			Instructions: "Explain purpose, architecture, main components, data flow and dependencies. Start with a one-paragraph mental model. Separate documented facts from inference.",
			Task:         "Explain {{name}} ({{kind}}). {{question}}", Focus: []string{"overview", "architecture"},
			Output: Answer, Ready: true,
		},
		{
			Name: "use", Summary: "Show how to use and operate the target", Question: "optional",
			Instructions: "Act as an operator's guide: exact commands, flags, config locations, expected output and common pitfalls. Prefer read-only inspection commands first.",
			Task:         "How do I use {{name}}? {{question}}", Focus: []string{"usage", "configuration"},
			Output: Answer, Ready: true,
		},
		{
			Name: "guide", Summary: "Walk through a goal step by step", Question: "required",
			Instructions: "Guide step by step: numbered steps, what each does, how to verify it worked, and what to do if it fails.",
			Task:         "Guide me through this with {{name}}: {{question}}", Focus: []string{"usage", "troubleshooting"},
			Output: Answer, Ready: true,
		},
		{
			Name: "develop", Summary: "Plan a change or feature for the target", Question: "required",
			Instructions: "Act as a senior developer of this project: find the extension points, propose the smallest coherent change, list the files to touch and how to test it. Do not claim to have changed anything.",
			Task:         "Plan this change to {{name}}: {{question}}", Focus: []string{"architecture", "rules"},
			Output: Answer, Ready: true,
		},
		{
			Name: "readme", Group: Write, Summary: "Write a README for the target", Question: "optional", Format: "md",
			Instructions: "Write a complete, accurate README in Markdown: one-line summary, features, install, usage with real commands, configuration, license. Only facts supported by the context; mark gaps with TODO.",
			Task:         "Write README.md for {{name}}. {{question}}", Focus: []string{"overview", "usage"},
			Output: Answer, Ready: true,
		},
		{
			Name: "man", Group: Write, Summary: "Write a man page (Markdown for go-md2man/pandoc)", Question: "optional", Format: "1.md",
			Instructions: "Write a man page in Markdown for go-md2man/pandoc: title line `% NAME(1)`, sections NAME, SYNOPSIS, DESCRIPTION, OPTIONS, COMMANDS, FILES, ENVIRONMENT, EXAMPLES, SEE ALSO. Only options supported by the context.",
			Task:         "Write the man page for {{name}}. {{question}}", Focus: []string{"usage", "configuration"},
			Output: Answer, Ready: true,
		},
		{
			Name: "tldr", Group: Write, Summary: "Write a tldr-pages entry", Question: "optional", Format: "md",
			Instructions: "Write one page in the tldr-pages format: `# name`, `> description` lines (with `> More information: <url>.` when known), then 5–8 examples, each `- Description:` followed by a backtick command using {{placeholders}}.",
			Task:         "Write the tldr page for {{name}}. {{question}}", Focus: []string{"usage"},
			Output: Answer, Ready: true,
		},
		{
			Name: "skill", Group: Write, Summary: "Write an Agent Skill (SKILL.md) that teaches agents the target", Question: "optional", Format: "md",
			Instructions: "Write one SKILL.md in the Agent Skills format: YAML frontmatter with `name` (lowercase-hyphen), `description` (what + when to use, trigger words), `license`, and `metadata` with Interlace hints `match-names`/`match-files`/`match-markers` as comma-separated strings; then sections Overview, Usage, Configuration, Troubleshooting, Rules. Compact, exact commands, only verified facts.",
			Task:         "Write the SKILL.md for {{name}}. {{question}}", Output: Answer, Ready: true,
		},
		{
			Name: "completions", Group: Write, Summary: "Write a zsh completion script", Question: "optional", Format: "zsh",
			Instructions: "Write a zsh completion script (#compdef) covering the subcommands and flags documented in the context. Output only the script in one code block.",
			Task:         "Write the zsh completion for {{name}}. {{question}}", Focus: []string{"usage"},
			Output: Answer, Ready: true,
		},
		{
			Name: "edit", Summary: "Change the target's files (not implemented yet)", Question: "required",
			Instructions: "Propose exact edits as unified diffs.",
			Task:         "Make this change to {{name}}: {{question}}", Needs: policy.Write, Output: Apply,
		},
		{
			Name: "wiki", Summary: "Write a knowledge entry and store it in the local wiki", Question: "optional",
			Instructions: "Write a compact wiki entry: summary, usage, configuration, links between concepts.",
			Task:         "Write the wiki entry for {{name}}. {{question}}", Output: Wiki, Ready: true,
		},
	} {
		Register(r)
	}
}
