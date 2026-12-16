progress: 5/8
last_touched: internal/wiki/fs.go, internal/engine/engine.go, internal/cli/info.go, PKGBUILD, flake.nix, .github/workflows/ci.yml, README.md, STATUS.md

## DONE
- Packaging (vendor, PKGBUILD, flake, manual CI) and FS wiki store with `--save`/`pages` merged (PRs #2, #3).
- `go test -mod=vendor ./...` green; live `tldr wrapi --save` stored and listed.

## NEXT
[6/8] `edit` recipe: parse unified diffs from the answer, show them, apply under policy `write` (internal/recipe/builtin.go, internal/engine/, new internal/apply/).
[7/8] MCP stdio front end over engine + `skills export` to harness dirs (independent of 6).
Later: [8] WrAPI chains for bulk wiki builds; flake untested (no nix locally).

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers self-register.
- WrAPI: `/v1/ask` ephemeral, role/context literal text, drivers via `/v1/models`.
- New deps need `go mod vendor`; CI gofmt checks cmd/ internal/ only.
