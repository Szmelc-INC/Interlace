progress: 8/11 (11 packaging part done)
last_touched: internal/pipeline/catalog.go, internal/pipeline/catalog_tree.go, internal/pipeline/catalog_po.go, internal/pipeline/catalog_ftl.go, internal/pipeline/flags.go, internal/pipeline/locales.go, internal/pipeline/docs.go, internal/tui/deep.go, internal/tui/tui.go, internal/cli/deep.go

## DONE
- 1–8.
- 6c: `internal/pipeline`, `interlace deep docs|locales`, agent `--steps 0`; catalogs JSON/YAML/PO/FTL (`catalogKinds`), man section from the source, TUI `:deep`; tests + live runs.
- 11 (packaging): public repo, SAUR PKGBUILD from `v*` tags, Core catalog + release `.exe`, Windows fixes + CI job. Gate green, `.exe` ran under wine.

## NEXT
[9/11] ROADMAP slice 6b: drivers library source, background `wrapi agent/chain start` from the TUI with `log -f` follow + history on done, `--fn` flag, `digest` runner over `max_chars`; paths internal/library, internal/provider, internal/engine. Then 9, 11 (man page), 10.

## PINNED CONTEXT
- Front ends call only `engine`; recipes/detectors/providers/library sources self-register.
- WrAPI via the `wrapi` program (WRAPI_ADDR); `done` event = result.
- Strings via `i18n.T` (English = key); TUI keys only via `m.is(action, k)`; new bubbles subpackages need `go mod vendor`.
- Release: `saur bump` on main → release.yml builds Core's `.exe`/`.gz`; SAUR builds `packaging/arch/PKGBUILD`.
