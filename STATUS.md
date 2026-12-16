progress: 4/11
last_touched: internal/library/library.go, internal/library/library_test.go, internal/tui/tui.go, internal/tui/views.go, internal/tui/tui_test.go, README.md, ROADMAP.md, STATUS.md

## DONE
- TUI views Chat/Library/Settings (f2–f4, :view, :history, :wiki); `internal/library` Source registry over history, wiki, skills, recipes; filter, preview, ctrl+o to chat.
- Headless TUI test + library test green; live tmux capture checked.

## NEXT
[5/11] ROADMAP.md slice 5: TUI Runs view — run chain/agent from TUI with streamed events (Job.OnEvent → tea msgs), list `wrapi agent ps`/`chain ps`, stop/resume; paths internal/tui/runs.go, internal/provider/wrapicli.go.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI agent/chain/prompt run via the `wrapi` program (WRAPI_ADDR env); `done` event = result.
- New bubbles subpackages need `go mod vendor`; strings go through `i18n.T`.
