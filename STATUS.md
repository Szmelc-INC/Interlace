progress: 3/8
last_touched: internal/tui/tui.go, internal/engine/engine.go, internal/cli/recipes.go, README.md, LICENSE, STATUS.md

## DONE
- Contracts + engine + CLI + thin TUI; live `interlace ask` via WrAPI returned context marker.
- `go test ./...` green; TUI pty smoke (dry run, palette, quit) OK.

## NEXT
[4/8] Packaging: `go mod vendor`, PKGBUILD, flake.nix (vendorHash null, like WRAPI), completions install, `.github/workflows/ci.yml` (workflow_dispatch only).
[5/8] Wiki FS store (`internal/wiki`) + `--save` + `wiki` recipe ready. (4 and 5 are independent.)
Later: [6] edit/apply under policy write, [7] MCP/export front end, [8] WrAPI chains + bulk wiki builds.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers self-register.
- WrAPI: `/v1/ask` ephemeral, role/context literal text, drivers via `/v1/models`.
- bubbletea init queries terminal background (upstream; harmless).
