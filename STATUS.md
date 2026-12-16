progress: 6/11
last_touched: internal/provider/runs.go, internal/provider/wrapicli.go, internal/provider/wrapicli_test.go, internal/library/runs.go, internal/tui/tui.go, internal/tui/views.go, internal/tui/tui_test.go, README.md, ROADMAP.md, STATUS.md

## DONE
- Slices 1–6: groups, history, env, i18n core, WrAPI agent/chain/prompts/runs/history, edit via agent, TUI Chat/Library/Settings with man, tldr, wiki, skills, recipes, runs.
- `go test -race` green; live: runs list, streamed `:agent`.

## NEXT
[7/11] ROADMAP.md slice 7: Polish catalog for every `i18n.T` key (extract keys, translate via WrAPI per `delegate` skill, test fmt verbs match), wrap remaining CLI/TUI strings, `answer_language` config in the role; paths internal/i18n/locales/pl.json, internal/compose, internal/cli, internal/tui. Then 6b, 8, 9, 11, 10.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI agent/chain/prompt/runs via the `wrapi` program (WRAPI_ADDR env); `done` event = result; events carry no run id.
- New bubbles subpackages need `go mod vendor`; strings go through `i18n.T`.
