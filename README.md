# Interlace

[![CI](https://github.com/Szmelc-INC/Interlace/actions/workflows/ci.yml/badge.svg)](https://github.com/Szmelc-INC/Interlace/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](go.mod)
[![SAUR](https://img.shields.io/badge/SAUR-interlace-105c5c?logo=archlinux&logoColor=white)](https://szmelc-inc.github.io/SAUR)
[![Windows](https://img.shields.io/badge/Windows-.exe-105c5c)](https://github.com/Szmelc-INC/Interlace/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-c0c0c0.svg)](LICENSE)

Universal, modular agentic interface layer: point any AI at anything (a project, a file, a program on PATH) and get help understanding, using, documenting and developing it.

Interlace detects the target, picks matching **skills** (Agent Skills `SKILL.md`, usable in Claude Code, Codex and other harnesses too), composes a compact context within a character budget, and asks the provider. The default provider is [WrAPI](https://github.com/Szmelc-INC/WrAPI) (free web AI chats on localhost); any OpenAI-compatible backend (Ollama, llama.cpp, OpenRouter, …) works too.

> Status: early development. Pipeline, CLI, TUI, local wiki, agents/chains and packaging work on Linux, macOS, FreeBSD and Windows; an MCP front end is next (see `STATUS.md`).

## Install

Arch Linux, from [SAUR](https://szmelc-inc.github.io/SAUR) (signed, `pacman -Syu` keeps it fresh):

```sh
curl -fsSL https://szmelc-inc.github.io/SAUR/add | sudo bash   # once: adds [saur]
sudo pacman -S interlace
```

Windows, macOS, FreeBSD or any Linux, with [Szmelc Core](https://github.com/Szmelc-INC/szmelc-core) (`szmelc update` keeps it fresh):

```powershell
irm https://szmelc-inc.github.io/szmelc-core/get.ps1 | iex     # Windows, PowerShell
szmelc install interlace
```

```sh
eval "$(curl -fsSL https://szmelc-inc.github.io/szmelc-core/get)"  # Linux, macOS, FreeBSD
szmelc install interlace
```

Or take a ready binary from the [latest release](https://github.com/Szmelc-INC/Interlace/releases/latest): `interlace_windows_amd64.exe` / `_arm64.exe`, `interlace_<os>_<arch>.gz` for the rest, checked by `SHA256SUMS`.

Nix (flake):

```sh
nix run github:Szmelc-INC/Interlace -- --help
nix build            # in a checkout: ./result/bin/interlace
nix develop          # shell with go and gopls
```

Go:

```sh
go install github.com/Szmelc-INC/Interlace/cmd/interlace@latest
```

From a checkout: `cd packaging/arch && makepkg -si` (Arch), `go build ./cmd/interlace` for the binary alone, or:

```sh
make install             # ~/.local (PREFIX=... changes it): binary, completions, icon, menu entry
make install DESKTOP=1   # the same plus a shortcut on the desktop
make desktop-shortcut    # only the shortcut, also for the Arch package
```

The Arch and Nix packages and `make install` add Interlace to the application menu; it opens the TUI in a terminal, with your home directory as the target.

### Windows notes

- Config lives in `%AppData%\interlace`, the wiki and history in `%LocalAppData%\interlace` (`XDG_CONFIG_HOME` / `XDG_DATA_HOME` still win when set).
- `interlace config edit` opens `$VISUAL`, `$EDITOR` or Notepad.
- The `man` and `info` readers appear when those programs exist; tldr uses a local cache or fetches pages; everything else works the same. Reader details: [LLM-DOCS.md](LLM-DOCS.md).
- Completions: `interlace completion powershell | Out-String | Invoke-Expression` (add it to `$PROFILE` to keep it).
- Stopping an agent or chain ends `wrapi` at once (Windows has no Ctrl-C for another process), so `resume` may lose the last step.

Packages ship bash, zsh and fish completions; otherwise generate them with `interlace completion bash|zsh|fish|powershell`.

## Quick start

```sh
go build -o interlace ./cmd/interlace
wrapi start                                   # WrAPI on 127.0.0.1:8787
./interlace ask . "how is this project built?"
./interlace explain ~/Projects/foo
./interlace doc tar                           # read existing docs, no AI: tldr, man, info, cheat.sh, Arch wiki
./interlace doc tar --all                     # every reader that has it; `doc --sources` shows what is installed
./interlace tldr rsync -o rsync.md            # AI writes a tldr page; programs on PATH are read via their man page
./interlace skill wrapi > SKILL.md            # generate an Agent Skill
./interlace inspect . --json                  # what was detected, which skills match
./interlace explain . --save                  # also store the answer in the local wiki
./interlace wiki ~/Projects/foo               # write a wiki entry
./interlace pages                             # list stored pages; `pages SLUG RECIPE` prints one
./interlace history -n 10                     # past jobs; `history ID` prints one
./interlace agent . "add a --verbose flag" -p exec   # a WrAPI agent works on the directory
./interlace agent . "port this to Go" -p exec --steps 0  # no reply or time limit (--max-time 4h sets one)
./interlace deep docs rsync --lang pl -o docs # read everything about it, write man, tldr, cheat, wtf and wiki pages
./interlace deep locales en.json --to pl,de -o locales  # translate a whole message catalog
./interlace edit . "fix the typo in README" -p write # edit = agent that may change files
./interlace chain run council . "is this design sound?"  # WrAPI chains (`chain`, `chain show NAME`)
./interlace explain . --runner chain:council --role reviewer  # any recipe via ask, agent or chain:NAME
./interlace prompts                           # WrAPI prompts for --role/--context/--system
./interlace env                               # every INTERLACE_* variable and its value
./interlace integrations                      # state of wrapi, szmelc-router, agentic, szmelc, szmelc-code (read-only)
./interlace                                   # TUI
```

The TUI has three views: **Chat** (f2) asks about the target, **Library** (f3) browses history, wiki pages, system man pages, tldr pages (local cache, `pages.<lang>` for the UI language), info manuals, cheat.sh, the Arch wiki (typing a name adds a `?` row that looks it up; online readers fetch on enter), skills, recipes, WrAPI chains, prompts, runs (ctrl+x stop, ctrl+r resume, live refresh) and WrAPI history (type to filter, exact names first, ←→ switch source, enter opens, ctrl+o takes an item back to the chat to ask again), **Settings** (f4) shows the key bindings, configuration, environment and language and changes them with `:set KEY VALUE`, `:unset KEY`, `:edit`. In Chat, `:agent TASK` lets an agent work on the target with its steps streamed; `:runner ask|agent|chain:NAME`, `:role`, `:context`, `:system` steer WrAPI, and `:policy write` raises the permission for the session (shown in red in the top bar); `:integrations` shows the state of the other Szmelc tools ([docs/integrations.md](docs/integrations.md)). `:` commands and the palette (tab) work everywhere; f1 lists the keys.

## Command groups

`interlace --help` sorts every command into one of three groups:

| Group | Meaning | Commands |
|---|---|---|
| **read** | input-reading: reads and processes | ask, explain, use, guide, develop, doc, inspect, compose, skills, recipes, pages, history, prompts |
| **write** | output-writing: produces or stores | readme, man, tldr, skill, completions, wiki, edit, deep |
| **exec** | managing-execution: runs and manages | agent, chain, drivers, integrations, config, env, locales, tui, version, completion |

Recipes carry their group (`recipe.Group`) and a runner: `ask` (one message), `agent` (`wrapi agent` works on the target directory) or `chain:NAME` (`wrapi chain run`). `--runner` overrides it for any recipe; a provider without agents or chains falls back to ask with a note. The policy decides what an agent may do:

| policy | agent flags |
|---|---|
| read | `-read-only -no-run` |
| write | `-no-run` (edits files) |
| exec | runs commands in the sandbox |
| full | commands may also use the network |

Chains see the target directory and may change it under `write`. Progress events stream to stderr (`-q` hides them); `--role`, `--context`, `--system` pick WrAPI prompts, `-i NAME=VALUE` sets chain inputs. See [ROADMAP.md](ROADMAP.md) for what comes next.

## Deep jobs

`interlace deep` runs long jobs unattended. Interlace gathers the inputs and checks the results in code; the AI is asked again, with the reasons, until every check passes or two rounds in a row bring no progress (exit code 1, with a list of what is missing). The same command again goes on where the last run ended.

- **`deep docs TOPIC [NOTES]`**: reads tldr, man, info, cheat.sh, the Arch wiki, a project's documents, `--source FILE` and, with `--research`, the web; then one agent run without limits (`--steps`, `--max-time` set them) writes `NAME.1` (in the section of the page it read, `wtf.6`, or `--section`; the topic `'passwd(5)'` reads that page only), `NAME.tldr.md`, `NAME.cheat`, `acronyms.NAME` (wtf) and `NAME.wiki.md`. `--lang pl,de` (or `all`) adds translations, `--name` sets the name used in titles and file names, `-o DIR` copies the pages, `--save` stores them in the wiki. Options that no source, or not the installed man page, mentions are reported, so read the warnings before publishing.
- **`deep locales FILE --to LANGS`**: adds the missing strings to `<lang>.EXT` in the format of FILE and refuses translations that lose a format verb or placeholder. Existing translations, their order and comments stay. `-o DIR`, or a path with `{lang}` such as `-o 'locales/{lang}/app.ftl'` or `-o 'config/locales/devise.{lang}.yml'`.
  - JSON, YAML: nested objects and lists, Rails files (`en:` on top); `--keys` is for catalogs whose keys are the original text. YAML anchors are refused. A YAML file that exists keeps its layout, only what is missing is added.
  - gettext `.po`, `.pot`: the `msgid` is translated, with every plural form the language has; fuzzy entries are reported.
  - Fluent `.ftl`: messages, terms, attributes and selections.

In the TUI: `:deep docs [TOPIC]` (default: the target) and `:deep locales FILE --to LANGS`, with the same flags except `--steps` and `--max-time` (no limits; esc cancels).

`-n` shows the plan without asking the AI. Everything read is sent to the AI provider; project files that look secret or that git ignores are left out.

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
| `internal/pipeline` | `Docs`, `Locales`: gather → AI → check → repair on top of the engine; a new format is a row of `Formats` |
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

### Other Szmelc providers

`provider: "openai"` speaks to any OpenAI-compatible endpoint — the rest of the Szmelc stack included. The
[szmelc-router](https://github.com/Szmelc-INC/szmelc-router) (`szmelc router start`, port 8788) fronts
45 sources behind one URL, and WRAPI itself also serves the OpenAI format with its drivers, `auto`, `pool`
and chain models as model ids:

`provider: "szmelc-router"` (alias `router`) is that endpoint with the Szmelc stack's shared contract built in:
`$SZMELC_ROUTER_URL` (default `http://127.0.0.1:8788`, `/v1` added), `$SZMELC_ROUTER_KEY` and
`$SZMELC_ROUTER_MODEL` (default `auto`; `wrapi/auto` or `wrapi/<driver>` = WRAPI's web chats inside the router).
`eval "$(szmelc-router env)"` sets them.

```sh
interlace ask . "how is this built?" --provider szmelc-router --model wrapi/auto
```

```json
{ "provider": "openai", "url": "http://127.0.0.1:8788/v1", "model": "wrapi/auto" }
```

```sh
interlace ask . "how is this built?" --provider openai --url http://127.0.0.1:8787/v1 --model pool
```

The native `wrapi` provider stays the default: only it brings Interlace's agents, chains and run resume.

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
