---
name: agent-skill
description: Writing and reviewing Agent Skills (SKILL.md files) — the format Interlace and agent harnesses (Claude Code, Codex, Gemini, …) use to teach agents about a tool. Use when the target contains SKILL.md or when asked to create a skill.
license: MIT
metadata:
  match-markers: "agent-skill, agent-instructions"
  match-files: "SKILL.md"
---

## Format
A skill is a directory `NAME/SKILL.md` (optional `scripts/`, `references/`, `assets/`) or, for Interlace, a single `NAME.md`.
Frontmatter (YAML): `name` (lowercase, digits, single hyphens, ≤64 chars, equals the directory name), `description` (what it does and when to use it, ≤1024 chars), optional `license`, `compatibility`, `metadata` (string to string map).
Interlace reads matching hints from metadata: `match-names`, `match-files`, `match-markers`, `match-languages`, `match-kinds`, `priority`.

## Writing
- The description decides when an agent loads the skill: name the tool, the tasks, and trigger words.
- Body: short sections (Overview, Usage, Configuration, Troubleshooting, Rules). Exact commands, paths and flags; no filler.
- Keep it under ~500 lines; move long reference material to `references/` and link it.
- Only verified facts: never invent flags, files or endpoints.
