progress: 7/11
last_touched: internal/config/config.go, internal/config/config_test.go, internal/i18n/keys_test.go, internal/i18n/locales/pl.json, internal/cli/info.go, internal/cli/root.go, .gitignore, README.md, ROADMAP.md, STATUS.md

## DONE
- Slices 1–7: groups, history, env, WrAPI agent/chain/prompts/runs, edit via agent, TUI Chat/Library/Settings (man, tldr, wiki, runs…), Polish pack (139 strings, WrAPI-translated, reviewed), `answer_language`.
- Fix: project config can no longer set provider/url/token/policy/wrapi_bin (test + live). `TestPackKeysExist` guards the pl pack. Tests green.

## NEXT
[8/11] ROADMAP.md slice 8: configurability — keymap and layout in config, theme presets, `config get/set/edit/init`, TUI Settings editing; paths internal/config, internal/cli/info.go, internal/tui. `config set` edits the raw file (never the effective config: secrets); `--project` refuses user-only keys; keymap help per action (no single helpText key). Then 6b, 9, 11, 10.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI agent/chain/prompt/runs via the `wrapi` program (WRAPI_ADDR env); `done` event = result.
- Strings go through `i18n.T` (English text = key); new bubbles subpackages need `go mod vendor`.
