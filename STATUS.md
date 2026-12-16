progress: 7/11
last_touched: internal/i18n/i18n.go, internal/i18n/i18n_test.go, internal/i18n/locales/pl.json, internal/compose/compose.go, internal/config/config.go, internal/engine/engine.go, internal/engine/engine_test.go, internal/cli/info.go, internal/cli/recipes.go, internal/cli/root.go, internal/tui/tui.go, README.md, ROADMAP.md, STATUS.md

## DONE
- Slices 1–7: groups, history, env, WrAPI agent/chain/prompts/runs, edit via agent, TUI Chat/Library/Settings (man, tldr, wiki, runs…), Polish pack (139 strings, WrAPI-translated, reviewed), `answer_language`.
- Tests green; `INTERLACE_LANG=pl` help and TUI checked live.

## NEXT
[8/11] ROADMAP.md slice 8: configurability — keymap and layout in config, theme presets, `config get/set/edit/init`, TUI Settings editing; paths internal/config, internal/cli/info.go, internal/tui. Then 6b, 9, 11, 10.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI agent/chain/prompt/runs via the `wrapi` program (WRAPI_ADDR env); `done` event = result.
- Strings go through `i18n.T` (English text = key); new bubbles subpackages need `go mod vendor`.
