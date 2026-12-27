# Integrations

Interlace sits in the Szmelc agent stack next to five tools. This page lists what each one
exposes, what Interlace already consumes, and the contract new adapters plug into.
`interlace integrations` (TUI: `:integrations`) shows their live state.

## Inventory

| tool | exposes | Interlace consumes today | next |
|---|---|---|---|
| **wrapi** (WrAPI, web AIs) | CLI (`wrapi help`; `status`, `drivers`, `chain`, `agent`, `prompts` with `--json`), HTTP on `127.0.0.1:8787` (OpenAI format, `WRAPI_ADDR`), MCP (`wrapi mcp`) | provider `wrapi` (runs the `wrapi` program: ask, agent, chains, prompts, runs), `drivers`; integration: `version`, `status --json`, `drivers --json` | driver health in the TUI drivers picker |
| **szmelc-router** (LLM router) | CLI (global `--json`: `providers list`, `mode`, `usage`, `route`, `models`), OpenAI-compatible HTTP on `127.0.0.1:8788` (`serve`), `env` for other tools | provider `szmelc-router` (alias `router`, `$SZMELC_ROUTER_URL`/`_KEY`); integration: `--version`, `--json providers list`, `--json mode` | `usage --json` limits next to the run, `route` preview before a job |
| **agentic** (agents, providers, budget) | CLI (global `--json`: `status`, `provider list`, `budget`, `army`, `autopilot`), TUI | integration: `--version`, `--json provider list` | size `agent`/`chain` runs by `budget plan`; hand jobs to `autopilot` |
| **szmelc** (Szmelc Core) | CLI: `agent` (toolkit door, `--json`), `scan`/`install`/`update` (packages; Interlace ships through it), `mcp`, `daemons` | integration: `--version`, `agent --json` (toolkit parts and their state) | `scan --json` for the Interlace update hint |
| **szmelc-code** (code harness, pi-based) | CLI: `-p` one-shot, `--mode json\|rpc`, `profile list`, `mcp`, `auth check` | integration: `--version`, `profile list` (active profile) | a `code` runner (`szmelc-code -p --mode json`), router preset via `szmelc-router env` |

Probes never call `szmelc-router probe`, `szmelc-code auth check`, `szmelc scan` or anything else that
reaches upstream services, spends quota or touches credentials.

## Contract (`internal/integration`)

- **Detect**: `LookPath(Program())`; not on PATH → state `missing`, no probe.
- **Status**: `Probe(ctx, *Status)` runs only read-only, local commands through `integration.Run`
  (no shell, `NO_COLOR=1`, 5 s timeout for the whole probe) and fills `Version`, `Summary`, `Details`.
  States: `ok`, `warn` (installed, a part is down), `missing`, `error` (probe failed; `error` holds why).
- **Actions**: `[]Action{Name, Argv, Help}`, commands the user can run next. Data only: Interlace shows
  them and never runs them.
- `integration.All(ctx, ids...)` probes in parallel; `integration.Markdown` renders the page used by the
  CLI (`--details`) and the TUI. `--json` prints `[]Status` as is:

```json
{"id": "wrapi", "title": "WrAPI (web AIs)", "program": "wrapi", "state": "ok",
 "path": "/home/u/.local/bin/wrapi", "version": "v0.22.0", "summary": "server ok, …",
 "details": [{"key": "server", "value": "ok"}], "actions": [{"name": "status", "argv": ["wrapi", "status"], "help": "…"}]}
```

## Adding an adapter

Implement `integration.Integration` (`ID`, `Title`, `Program`, `Probe`) and call `integration.Register` in
an `init`. The command, its completion, `--json` and the TUI page pick it up with no caller changes.
Tests replace `integration.Run` and `integration.LookPath` with fakes, so they never need the real tools.
