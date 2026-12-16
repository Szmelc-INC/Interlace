progress: 8/11
last_touched: internal/config/config.go, internal/config/edit.go, internal/config/edit_test.go, internal/cli/config.go, internal/cli/info.go, internal/cli/root.go, internal/tui/tui.go, internal/tui/views.go, internal/tui/tui_test.go, internal/i18n/locales/pl.json, README.md, ROADMAP.md, STATUS.md

## DONE
- Slices 1–7 (groups, history, env, WrAPI agent/chain/prompts/runs, TUI views, pl pack).
- Slice 8: `keys`/`layout`/`theme.preset` (dark, contrast, mono), `config get/set/unset/edit/init/keys` (`--project`), TUI keymap + generated help + `:set/:unset/:edit` live. Tests green (TestRebindKey).

## NEXT
[9/11] ROADMAP slice 6b: drivers library source, background `wrapi agent/chain start` from the TUI with `log -f` follow + history on done, `--fn` flag, `digest` runner over `max_chars`; paths internal/library, internal/provider, internal/engine. Then 9, 11, 10.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI via the `wrapi` program (WRAPI_ADDR); `done` event = result.
- Strings via `i18n.T` (English = key); TUI keys only via `m.is(action, k)`; new bubbles subpackages need `go mod vendor`.
