# LLM-DOCS: documentation readers

Compact reference for agents (and people) on how Interlace reads existing documentation.
`interlace doc` never calls an AI; `interlace man` / `interlace tldr` are different: they ask the AI to write new pages.

## Commands

| Command | Does |
|---|---|
| `interlace doc NAME...` (alias `read`) | first hit, readers tried in order tldr, man, info, then online ones |
| `interlace doc NAME --all` | every hit, separated by `---` |
| `interlace doc -s man,info NAME` | only these readers, in this order (online ones included) |
| `interlace doc NAME --online` | also ask cheat.sh / Arch wiki when a local reader hit |
| `interlace doc --sources [--json]` | readers, ready or missing, what they need, how to get them |
| `interlace doc NAME --json` | `[{source, title, markdown, path}]` |
| `interlace doc NAME --raw` / `-o FILE` | Markdown as is (no rendering) / into a file |

- Several words are joined with `-` (`doc git commit` → `git-commit`), except for `-s archwiki`, which keeps page titles with spaces.
- Man sections: `doc "ls(1)"` or `doc 1 ls` ask the man reader only. All variables also show in `interlace env`.
- Exit code 1 and `no documentation found` when no reader has the page; reader failures (timeouts) are warnings on stderr.
- TUI (f3 Library): each reader is a source in the sidebar. Type a name: the last row `?` looks it up by name, even if the list does not hold it. Online readers fetch only after enter.

## Writing documentation (AI)

`interlace deep docs TOPIC` feeds every page the readers find to an agent, which writes the formats below; code checks each file and sends failures back.

| `--format` | File | Checked for |
|---|---|---|
| `man` | `NAME.SECTION` (roff) | `.TH` with the right section, NAME/SYNOPSIS/DESCRIPTION, no file or command requests, groff warnings (when groff is installed) |
| `tldr` | `NAME.tldr.md` | title, description, 3 to 8 examples with one command each |
| `cheat` | `NAME.cheat` (cheat, cheat.sh) | at least 5 `# comment` + command groups, no fences |
| `wtf` | `acronyms.NAME` (`wtf -f FILE TERM`) | `ACRONYM<TAB>meaning` lines |
| `wiki` | `NAME.wiki.md` | title, at least 4 sections, closed fences, length |

`-n` plan only, `--section N` (default: the section of the man page read, or of `NAME.N` in the project, else 1), `--name NAME` for titles and files, `-l pl,de` translations in `pl/`, `de/`, `-o DIR`, `--force`, `--fresh`, `--save`, `--json`. Exit code 1: something is missing; run it again to go on.

## Completions

`interlace completion bash|zsh|fish|powershell` (installed by the PKGBUILD and flake). `doc` completes NAME from the local tldr page cache and `-s/--source` from the reader IDs.

## Readers

| ID | Format | Needs | How to get it (Arch) | Offline |
|---|---|---|---|---|
| `tldr` | tldr-pages Markdown | a tldr client cache: `$TLDR_CACHE_DIR`, tealdeer, tldr (python), tlrc | `pacman -S tealdeer && tldr --update` | yes; without a cache it fetches pages from GitHub (cached 30 days) |
| `man` | roff, rendered by `man -P cat` | `man` (man-db or mandoc) | `pacman -S man-db man-pages` | yes |
| `info` | GNU Texinfo, `info -o -` (one node; `NAME` may be a manual or an index entry like `ls`) | `info` | `pacman -S texinfo` | yes |
| `cheat` | cheat.sh plain text (`?T`) | network | nothing to install (`CheatURL` may point at a self-hosted cheat.sh) | cache only (7 days) |
| `archwiki` | Arch wiki | offline: `arch-wiki-docs` HTML in `/usr/share/doc/arch-wiki/html/en` or `$ARCH_WIKI_DIR`; else wiki.archlinux.org (`action=raw`, redirects followed, MediaWiki → Markdown, rough) | `pacman -S arch-wiki-docs` | with arch-wiki-docs, else cache only (7 days) |

Missing tools degrade: a reader whose program is absent is not registered (shown `missing` in `--sources`), the rest keep working.

## Environment

| Variable | Effect |
|---|---|
| `INTERLACE_OFFLINE=1` | online readers serve only their cache |
| `INTERLACE_DOC_CACHE` | cache directory (default `$XDG_CACHE_HOME/interlace/doc`) |
| `TLDR_CACHE_DIR` | tldr pages directory (also `pages.<lang>` next to it for the UI language) |
| `ARCH_WIKI_DIR` | offline Arch wiki HTML directory |
| `INFOPATH` | extra info directories (their `dir` files feed the TUI list) |

## Adding a reader

Write a `library.Source` that also implements `library.Looker` (`Lookup(ctx, name) (Doc, error)`, `ErrNoPage` when absent) and, if it needs the network, `library.Remote`. Register it in an `init` with `library.Register(order, factory)` (return nil when its tool is missing), add a `library.Readers` row (needs, install hint) and its ID to `library.DocOrder`. `interlace doc`, `--sources`, completion and the TUI pick it up; no caller changes.

Not yet: `wtf` (acronyms), gentoo wiki, devdocs, navi/cheat local sheets (follow-ups of SZTAB T-0155).
