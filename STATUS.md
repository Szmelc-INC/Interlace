progress: 1/11
last_touched: ROADMAP.md, README.md, STATUS.md, internal/recipe/recipe.go, internal/recipe/builtin.go, internal/provider/runner.go, internal/history/history.go, internal/history/history_test.go, internal/i18n/i18n.go, internal/i18n/i18n_test.go, internal/i18n/locales/pl.json, internal/config/config.go, internal/engine/engine.go, internal/engine/engine_test.go, internal/cli/root.go, internal/cli/recipes.go, internal/cli/manage.go

## DONE
- Contracts: recipe Group/Runner, CLI groups read/write/exec, history store + `history`, `config.EnvVars` + `env`, `i18n.T` + `locales`, provider `Chainer`/`Agenter`/`Prompter`.
- `go test -mod=vendor ./...` green; dry jobs listed by `interlace history`; `INTERLACE_LANG=pl --help` shows Polish groups.

## NEXT
[2/11] ROADMAP.md slice 2: WrAPI exec adapter implementing runner.go interfaces (`wrapi -addr H:P -json …` JSONL, SIGINT cancel, `wrapi_bin`), commands agent/chain/prompts (internal/cli/exec.go), engine Runner dispatch.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers self-register.
- WrAPI agent/chain/prompt are CLI-only (no HTTP); events: chain/agent `Event` JSONL, `done` carries the result.
- New deps need `go mod vendor`; strings go through `i18n.T`.
