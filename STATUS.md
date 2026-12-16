progress: 3/11
last_touched: internal/provider/wrapicli.go, internal/provider/wrapicli_test.go, internal/provider/provider.go, internal/engine/runner.go, internal/engine/engine.go, internal/engine/engine_test.go, internal/recipe/builtin.go, internal/cli/exec.go, internal/cli/recipes.go, internal/cli/root.go, README.md, ROADMAP.md, STATUS.md

## DONE
- WrAPI exec adapter (chains, agents, prompts; JSONL events, SIGINT cancel), `agent`/`chain`/`prompts`, `--runner/--role/--context/--system/-i`; `edit` = agent under policy write.
- Tests green (fake wrapi via TestMain); live agent, chain critique and edit verified.

## NEXT
[4/11] ROADMAP.md slice 4: TUI view registry (Chat, Library, History, Runs, Settings) + `internal/library` Source (List/Get) over wiki, history, skills, recipes; paths internal/tui/, internal/library/.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers self-register.
- WrAPI agent/chain/prompt run via the `wrapi` program (WRAPI_ADDR env); `done` event = result.
- New bubbles subpackages need `go mod vendor`; strings go through `i18n.T`.
