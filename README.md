# Interlace

[![CI](https://github.com/Szmelc-INC/Interlace/actions/workflows/ci.yml/badge.svg)](https://github.com/Szmelc-INC/Interlace/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Universal, modular agentic interface layer: point any AI at anything (a project, a file, a program on PATH) and get help understanding, using, documenting and developing it.

Interlace detects the target, picks matching **skills** (Agent Skills `SKILL.md`, usable in Claude Code, Codex and other harnesses too), composes a compact context within a character budget, and asks the provider. The default provider is [WrAPI](https://github.com/Szmelc-INC/WrAPI) (free web AI chats on localhost); any OpenAI-compatible backend (Ollama, llama.cpp, OpenRouter, …) works too.

> Status: early development. Pipeline, CLI, TUI, local wiki and packaging work; file edits (policy `write`) and an MCP front end are next (see `STATUS.md`).

## Install

Arch Linux (builds from the local checkout with vendored modules, no network):

```sh
git clone git@github.com:Szmelc-INC/Interlace.git && cd Interlace
makepkg -si
```

Nix (flake):

```sh
nix build            # ./result/bin/interlace
nix run . -- --help
nix develop          # shell with go and gopls
```

Go (the repo is private, so skip the public proxy):

```sh
GOPRIVATE=github.com/Szmelc-INC go install github.com/Szmelc-INC/Interlace/cmd/interlace@latest
```

Packages ship bash, zsh and fish completions; otherwise generate them with `interlace completion bash|zsh|fish`.

## Quick start

```sh
go build -o interlace ./cmd/interlace
wrapi start                                   # WrAPI on 127.0.0.1:8787
./interlace ask . "how is this project built?"
./interlace explain ~/Projects/foo
./interlace tldr rsync -o rsync.md            # programs on PATH are read via their man page
./interlace skill wrapi > SKILL.md            # generate an Agent Skill
./interlace inspect . --json                  # what was detected, which skills match
./interlace explain . --save                  # also store the answer in the local wiki
./interlace wiki ~/Projects/foo               # write a wiki entry
./interlace pages                             # list stored pages; `pages SLUG RECIPE` prints one
./interlace history -n 10                     # past jobs; `history ID` prints one
./interlace agent . "add a --verbose flag" -p exec   # a WrAPI agent works on the directory
./interlace edit . "fix the typo in README" -p write # edit = agent that may change files
./interlace chain run council . "is this design sound?"  # WrAPI chains (`chain`, `chain show NAME`)
./interlace explain . --runner chain:council --role reviewer  # any recipe via ask, agent or chain:NAME
./interlace prompts                           # WrAPI prompts for --role/--context/--system
./interlace env                               # every INTERLACE_* variable and its value
./interlace                                   # TUI
```

The TUI has three views: **Chat** (f2) asks about the target, **Library** (f3) browses history, wiki pages, system man pages, tldr pages (local cache, `pages.<lang>` for the UI language), skills, recipes, WrAPI chains, prompts, runs (ctrl+x stop, ctrl+r resume, live refresh) and WrAPI history (type to filter, exact names first, ←→ switch source, enter opens, ctrl+o takes an item back to the chat to ask again), **Settings** (f4) shows the key bindings, configuration, environment and language and changes them with `:set KEY VALUE`, `:unset KEY`, `:edit`. In Chat, `:agent TASK` lets an agent work on the target with its steps streamed; `:runner ask|agent|chain:NAME`, `:role`, `:context`, `:system` steer WrAPI, and `:policy write` raises the permission for the session (shown in red in the top bar). `:` commands and the palette (tab) work everywhere; f1 lists the keys.

## Command groups

`interlace --help` sorts every command into one of three groups:

| Group | Meaning | Commands |
|---|---|---|
| **read** | input-reading: reads and processes | ask, explain, use, guide, develop, inspect, compose, skills, recipes, pages, history, prompts |
| **write** | output-writing: produces or stores | readme, man, tldr, skill, completions, wiki, edit |
| **exec** | managing-execution: runs and manages | agent, chain, drivers, config, env, locales, tui, version, completion |

Recipes carry their group (`recipe.Group`) and a runner: `ask` (one message), `agent` (`wrapi agent` works on the target directory) or `chain:NAME` (`wrapi chain run`). `--runner` overrides it for any recipe; a provider without agents or chains falls back to ask with a note. The policy decides what an agent may do:

| policy | agent flags |
|---|---|
| read | `-read-only -no-run` |
| write | `-no-run` (edits files) |
| exec | runs commands in the sandbox |
| full | commands may also use the network |

Chains see the target directory and may change it under `write`. Progress events stream to stderr (`-q` hides them); `--role`, `--context`, `--system` pick WrAPI prompts, `-i NAME=VALUE` sets chain inputs. See [ROADMAP.md](ROADMAP.md) for what comes next.

## Pipeline

```
input ─▶ target.Inspect ─▶ skill.Select ─▶ compose.Build ─▶ policy ─▶ provider.Ask ─▶ answer
```

| Package | Contract |
|---|---|
| `internal/target` | `Detector` registry → `Target` (dir/file; binary via `man`, `--help` only with policy `exec`) |
| `internal/skill` | SKILL.md parser, layered store (builtin → `~/.config/interlace/skills` → `.interlace/skills`), matching via `metadata.match-*` |
| `internal/recipe` | Registry of tasks (ask, explain, use, guide, develop, readme, man, tldr, skill, completions, wiki, agent, edit), each with a group and a runner |
| `internal/compose` | Pure: recipe + target + skills → role / context / task within `max_chars` |
| `internal/policy` | `read < write < exec < full` |
| `internal/provider` | `Provider` registry: `wrapi` (native `/v1/ask`; chains, agents, prompts through the `wrapi` program, JSONL events), `openai`, `ollama`, `dry` |
| `internal/engine` | `Plan` / `Execute` / `Run`, the only API the CLI and TUI use |
| `internal/history` | Every job that reached a provider, `~/.local/share/interlace/history.jsonl` |
| `internal/i18n` | `T("English text")` with locale packs: built-in `pl`, user `~/.config/interlace/locales/<lang>.json` |
| `internal/wiki` | Local knowledge base (`~/.local/share/interlace/wiki`: `index.json`, `<slug>/<recipe>.md`, history) |

New recipes, detectors and providers register themselves; the CLI generates a command per recipe.

## Configuration

`interlace config` prints the effective settings and their sources: defaults → `~/.config/interlace/config.json` → `.interlace/config.json` → `INTERLACE_*` env → flags.

```json
{ "provider": "wrapi", "driver": "pool", "policy": "read", "max_chars": 12000, "timeout_sec": 180,
  "locale": "pl", "history": true, "wrapi_bin": "wrapi" }
```

`interlace env` lists every environment variable with its config key and current value.

Edit without opening the file: `interlace config init` writes a starting file, `config get KEY` prints one effective value, `config set KEY VALUE` / `config unset KEY` change the file (`--project` for `.interlace/config.json`), `config edit` opens `$VISUAL`/`$EDITOR` and checks the result, `config keys` lists every key (shell completion knows them too). `set` writes only the file itself, never values from the environment, and refuses unknown keys, wrong types and user-only keys in a project file.

```sh
interlace config set theme.preset mono          # dark (default), contrast, mono
interlace config set theme.accent '#105c5c'     # a color overrides the preset
interlace config set keys.palette ctrl+space,f9 # rebind a TUI action
interlace config set layout.library_list_pct 50 # also library_side, wide_min
```

`keys` maps TUI actions to keys (`view.chat`, `view.library`, `view.settings`, `submit`, `palette`, `help`, `cancel`, `quit`, `up`, `down`, `top`, `bottom`, `scroll.up`, `scroll.down`, `source.prev`, `source.next`, `use`); a file lists only what it rebinds. One-character keys (and ←→) act only while the input line is empty; ctrl+c always quits. In the TUI, `:set KEY VALUE`, `:unset KEY` and `:edit` do the same on the user file; keys, theme and layout apply at once, the help (f1) and Settings show the current bindings.

A project file (`.interlace/config.json`) travels with code that may be anyone's, so it cannot set `provider`, `url`, `token`, `token_env`, `policy` or `wrapi_bin`: those come only from your own config, the environment or flags. Interlace warns when a project file tries.

### Languages

The UI language comes from `locale`, else `INTERLACE_LANG`, `LC_ALL`, `LC_MESSAGES`, `LANG` (`pl_PL.UTF-8` → `pl`). Built in: English and Polish (`INTERLACE_LANG=pl interlace --help`). A locale pack is a flat JSON object `{"English text": "translation"}`; drop `<lang>.json` into `interlace locales path` to add a language or override strings (`interlace locales` lists them). Translations must keep the `%s`/`%d`/`%q` verbs of the English text; the test suite checks the built-in packs.

`answer_language` (or `INTERLACE_ANSWER_LANG`) makes the AI answer in a language: a name or code (`Polish`, `pl`), or `auto` for the UI language; code, commands and paths stay unchanged.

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
