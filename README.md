# Interlace

Universal, modular agentic interface layer: point any AI at anything (a project, a file, a program on PATH) and get help understanding, using, documenting and developing it.

Interlace detects the target, picks matching **skills** (Agent Skills `SKILL.md`, usable in Claude Code, Codex and other harnesses too), composes a compact context within a character budget, and asks the provider. The default provider is [WrAPI](https://github.com/Szmelc-INC/WrAPI) (free web AI chats on localhost); any OpenAI-compatible backend (Ollama, llama.cpp, OpenRouter, …) works too.

> Status: early development. The pipeline, CLI and TUI work; the wiki store, file edits and packaging are next (see `STATUS.md`).

## Quick start

```sh
go build -o interlace ./cmd/interlace
wrapi start                                   # WrAPI on 127.0.0.1:8787
./interlace ask . "how is this project built?"
./interlace explain ~/Projects/foo
./interlace tldr rsync -o rsync.md            # programs on PATH are read via their man page
./interlace skill wrapi > SKILL.md            # generate an Agent Skill
./interlace inspect . --json                  # what was detected, which skills match
./interlace                                   # TUI
```

## Pipeline

```
input ─▶ target.Inspect ─▶ skill.Select ─▶ compose.Build ─▶ policy ─▶ provider.Ask ─▶ answer
```

| Package | Contract |
|---|---|
| `internal/target` | `Detector` registry → `Target` (dir/file; binary via `man`, `--help` only with policy `exec`) |
| `internal/skill` | SKILL.md parser, layered store (builtin → `~/.config/interlace/skills` → `.interlace/skills`), matching via `metadata.match-*` |
| `internal/recipe` | Registry of tasks (ask, explain, use, guide, develop, readme, man, tldr, skill, completions; edit and wiki are stubs) |
| `internal/compose` | Pure: recipe + target + skills → role / context / task within `max_chars` |
| `internal/policy` | `read < write < exec < full` |
| `internal/provider` | `Provider` registry: `wrapi` (native `/v1/ask`), `openai`, `ollama`, `dry` |
| `internal/engine` | `Plan` / `Execute` / `Run`, the only API the CLI and TUI use |
| `internal/wiki` | Local knowledge base contract and on-disk layout |

New recipes, detectors and providers register themselves; the CLI generates a command per recipe.

## Configuration

`interlace config` prints the effective settings and their sources: defaults → `~/.config/interlace/config.json` → `.interlace/config.json` → `INTERLACE_*` env → flags.

```json
{ "provider": "wrapi", "driver": "pool", "policy": "read", "max_chars": 12000, "timeout_sec": 180 }
```

Global flags: `--provider/-P`, `--url`, `--driver/-d`, `--model/-m`, `--policy/-p`, `--max-chars`, `--timeout`, `--json`, `--no-color` (also `NO_COLOR`). Completions: `interlace completion bash|zsh|fish`.

## Skills

```markdown
---
name: mytool
description: What mytool is and when to use this skill.
metadata:
  match-names: "mytool"
  match-files: "mytool.toml"
  match-markers: "go-module"
---
## Usage
…
```

## License

MIT
