progress: 5/11
last_touched: internal/library/system.go, internal/library/system_test.go, internal/library/library.go, internal/library/library_test.go, internal/tui/views.go, internal/tui/tui_test.go, README.md, ROADMAP.md, STATUS.md

## DONE
- Slices 1–4 and 6: groups, history, env, i18n, WrAPI agent/chain/prompts, edit via agent, TUI Chat/Library/Settings; Library sources man, tldr, WrAPI chains, prompts; ranked filter.
- Tests green; live tmux: `tar(1)` ranks first, man fits the preview.

## NEXT
[5/11] ROADMAP.md slice 5: TUI Runs view — run chain/agent from TUI with streamed events (Job.OnEvent → tea msgs), list `wrapi agent ps`/`chain ps`, stop/resume; paths internal/tui/runs.go, internal/provider/wrapicli.go. Then 7 (pl catalog, delegate translation to WrAPI), 8, 9, 10, 11.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI agent/chain/prompt run via the `wrapi` program (WRAPI_ADDR env); `done` event = result.
- New bubbles subpackages need `go mod vendor`; strings go through `i18n.T`.
