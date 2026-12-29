# Roadmap

A DAG of slices. Each slice is one branch, one PR, one context: read
`STATUS.md`, do the slice named in `## NEXT`, verify with
`go test -mod=vendor ./...`, merge, rewrite `STATUS.md`.

Command groups (frozen in slice 1):

| group | meaning                                   | commands |
|-------|-------------------------------------------|----------|
| read  | input-reading: reads and processes        | ask explain use guide develop inspect compose skills recipes pages history prompts |
| write | output-writing: produces or stores        | readme man tldr skill completions wiki edit deep |
| exec  | managing-execution: runs and manages      | agent chain tui drivers config env locales version completion help |

| id | slice | deps | paths | done when |
|----|-------|------|-------|-----------|
| 1 ✓ | Contracts: `recipe.Group`/`Runner`, CLI groups read/write/exec, `history` store written by the engine + `interlace history`, `config.EnvVars` registry + `interlace env`, `i18n.T` (gettext-style keys, en fallback, embedded + user packs), `provider` capability interfaces (`Chainer`, `Agenter`, `Prompter`) | – | internal/{recipe,cli,history,config,i18n,provider,engine} | tests green, `interlace history` lists a dry run |
| 2 ✓ | WrAPI exec adapter (`wrapi … -json` JSONL events, SIGINT cancel, `wrapi_bin`), `interlace agent`, `interlace chain [list\|show\|run]`, `interlace prompts`; recipe `Runner` dispatch (`agent`, `chain:NAME`, fallback ask); `--role/--context/--system` | 1 | internal/provider/wrapicli.go, internal/engine, internal/cli/exec.go | fake-wrapi test passes; live `interlace chain list` |
| 3 ✓ | `edit` via `wrapi agent` (policy read → `-read-only -no-run`, write → `-no-run`, exec → run, full → `-net`) | 2 | internal/recipe/builtin.go, internal/engine | dry/fake test; live edit on a scratch dir |
| 4 ✓ | TUI view registry: Chat, Library, History, Runs, Settings; `library.Source` (List/Get) over wiki, history, skills, recipes | 1 | internal/tui/, internal/library/ | TUI opens, tabs switch, preview renders |
| 5 ✓ | TUI runs: `:agent`/`:runner`/`:role`/`:context`/`:system`/`:policy` in Chat with streamed events; Library sources WrAPI runs (log, ctrl+x stop, ctrl+r resume, live refresh) and WrAPI history | 2, 4 | internal/provider/runs.go, internal/library/runs.go, internal/tui | race-tested fake provider; live runs + agent |
| 6 ✓ | Library sources: system `man`, tldr cache, WrAPI chains, prompts (runs and WrAPI history came with 5) | 2, 4 | internal/library/ | each source lists + previews |
| 6b | Leftovers: drivers source, background start (`wrapi agent/chain start`) from the TUI with `log -f` follow and history recording on done, `--fn` flag, `digest` runner for targets over `max_chars` | 5 | internal/library, internal/provider, internal/engine | fake + live |
| 6c ✓ | Deep jobs: `interlace deep docs` (sources → agent → checks → repair, all formats, translations) and `deep locales` (JSON, YAML, gettext, Fluent catalogs), TUI `:deep`, `--steps 0`/`--max-time` for agents | 2, 6 | internal/pipeline, internal/cli/deep.go, internal/tui/deep.go | fake-provider tests; live run |
| 7 ✓ | i18n catalogs: `pl` pack, all CLI/TUI strings through `T`, `interlace locales`, `answer_language` in the role | 1 | internal/i18n/locales/, internal/compose | `INTERLACE_LANG=pl interlace --help` is Polish |
| 8 ✓ | Configurability: keymap, layout, theme presets, `config get/set/edit/init`, TUI Settings editing | 4 | internal/config, internal/tui | rebinding a key works |
| 9 | UX polish: translate flag usages (cobra), `interlace locales template` (keys for a new pack), multiline input, input history (↑), fuzzy filter, toasts, OSC52 copy, save/export, help from keymap, empty states, onboarding | 4, 8 | internal/tui | manual run |
| 10 | MCP stdio front end + `skills export` to harness dirs | 2 | internal/mcp, internal/cli | MCP initialize/tools/list round trip |
| 11 ◐ | Docs/packaging: README, man page, completions, PKGBUILD/flake bump. Done: public repo, SAUR `packaging/arch/PKGBUILD` (version from `v*` tags), Szmelc Core catalog + release `.exe` (Windows), Windows CI job; left: man page | all | README.md, packaging/arch/PKGBUILD, flake.nix | build + `makepkg --verifysource` |

Bulk/mechanical leaves (catalog translation, tldr/man drafts for the wiki)
go to WrAPI (`wrapi chain`, `wrapi_batch`) and are verified before use.
