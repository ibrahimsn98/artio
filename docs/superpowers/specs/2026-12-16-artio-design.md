# artio: design

## Context

Greenfield, open-source project in `/Users/ibrahim/artio` (empty repo, `main`, no commits).
People who run several coding agents (Claude Code, Codex, OpenCode, Pi, OMP) currently manage each
one's marketplaces, plugins, skills and MCP servers by hand, in five different file formats and
locations. artio is a single Go binary that shows and changes all of it, per tool, from a CLI and
from a web UI embedded in the same binary. It can also check for and apply marketplace, plugin and
skill updates.

## Intent

- One place to see what every local agent has installed, and to change it without learning each
  tool's file layout.
- Each tool stays in charge of its own state. artio is a console over that state, not a new
  source of truth.
- Open source and contributor-friendly: clear hexagonal layering and one adapter per tool, so adding
  a sixth tool means adding one package.

## Goals (v1)

- Five tools: Claude Code, Codex, OMP, OpenCode, Pi.
  - Claude Code, Codex and OMP are verified against real files on this machine.
  - OpenCode and Pi are built from their docs and tested against fixture files.
- Per tool:
  - **Marketplaces:** list, add, remove, update (refresh).
  - **Plugins:** list installed and available (from marketplace catalogs); install, uninstall,
    enable, disable, update.
  - **Skills:** list, view (`SKILL.md` metadata and body), delete, update.
  - **MCP servers:** list, view, add, edit, remove; enable and disable where the tool supports it.
- Update checks run on demand (`artio update check`, a UI button), plus automatically when the UI
  opens if cached results are older than 6 hours. Nothing runs in the background.
- The CLI and the UI can do exactly the same things.
- User-wide scope only. Every entity still carries `Scope` (`user` | `project`) so project scope can
  be added later without a rewrite.

## Non-goals (v1)

- No cross-tool apply, copy or sync. "Per-tool only" was the user's explicit choice.
- No installing new standalone skills (from git or a folder). Skills arrive inside plugins or from
  external installers.
- No project-scope management. No OMP profiles other than the default.
- No history or undo log. A single `.bak` per file edit is the only safety net.
- No background daemon or scheduler.

## Anti-goals (failure even if it "works")

- Corrupting or reformatting a tool's config: lost comments, reordered keys, dropped unknown keys,
  wrong file permissions.
- Fighting a running tool: writing `~/.claude.json` behind Claude Code's back when a CLI exists.
- A local web server that any website can drive. MCP entries run commands, so this would be remote
  code execution.
- Showing secrets (MCP `env` and `headers` values) in plain text by default.

## Recon: how each tool stores this today

| Tool | Marketplaces | Plugins (installed / enabled) | MCP servers | Skills |
|---|---|---|---|---|
| Claude Code (`~/.claude`, `CLAUDE_CONFIG_DIR`) | `plugins/known_marketplaces.json` + `settings.json#extraKnownMarketplaces`; clones in `plugins/marketplaces/<name>/.claude-plugin/marketplace.json` | `plugins/installed_plugins.json` (v2: id → [{scope, installPath, version, gitCommitSha, …}]) / `settings.json#enabledPlugins` | `~/.claude.json#mcpServers` (user); `projects[path].mcpServers` (project, out of scope) | `skills/<name>/SKILL.md`; may be a symlink into `~/.agents/skills` |
| Codex (`~/.codex`, `CODEX_HOME`) | `config.toml [marketplaces.<name>] source_type/source` | `config.toml [plugins."<name>@<mkt>"] enabled`; cache in `plugins/cache/<mkt>/<name>` | `config.toml [mcp_servers.<name>]` (+ `.env` subtable) | `skills/`; `skills/.system/*` are built-in and read-only |
| OMP (`~/.omp`) | `marketplaces.json` (v1; Claude-format catalogs at `catalogPath`) | `plugins/installed_plugins.json` (Claude v2 shape) + `plugins/omp-plugins.lock.json` (`enabled`) | `agent/mcp.json#mcpServers` (Claude shape) | `agent/skills/` |
| OpenCode (`~/.config/opencode`, `OPENCODE_CONFIG_DIR`) | none | `opencode.json[c]#plugin` (npm specs) + `plugins/` dir | `opencode.json[c]#mcp` (`type: local\|remote`, `enabled`) | `skills/` (docs also say `skill/`: read both) |
| Pi (`~/.pi/agent`) | none | `settings.json#packages` (npm/git) | not supported (extensions only) | `skills/` |

- Shared skills installer: `~/.agents/.skill-lock.json` (v3) records source repo, commit and folder
  hash. It symlinks into each agent's skills dir.
- Native CLIs:
  - Claude: `claude plugin {install,uninstall,enable,disable,update,marketplace …}`,
    `claude mcp {add-json,remove,list,get} --scope user`.
  - OMP: `omp plugin {install,uninstall,list,enable,disable,marketplace,upgrade} [--json] [--dry-run]`.
  - Codex is not on PATH; it ships at
    `/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex`.
    It has `codex plugin {add,list,remove,marketplace {add,list,upgrade,remove}}` and
    `codex mcp {list,get,add,remove}`. There is no plugin enable/disable or update command:
    enable/disable is a `config.toml` edit, and a plugin update is `marketplace upgrade` then
    re-`add`.
  - Pi: `pi install|remove|update`.
  - OpenCode: `opencode mcp …`.
- Toolchain here: Go 1.27.4, Node 22, pnpm 11, golangci-lint 2.12.

## Approaches considered

| | How | Trade-off | Verdict |
|---|---|---|---|
| **A** | Read files directly; change through the tool's own CLI when it has a command, otherwise a safe direct file edit | Two code paths per tool; fast UI; tools keep their caches and lock files consistent | **Chosen by user** |
| B | Read and write files only; artio reimplements installs | Works without CLIs, but duplicates five tools' install logic and breaks quietly on layout changes | Rejected |
| C | CLI for everything, including reads | Least code, but slow lists, CLIs lack JSON output, and nothing works without a CLI | Rejected |

Storage: **plain JSON files** (user's choice) instead of SQLite and sqlc. The only state is settings
and update-check results.

## Decided by the user

- Per-tool only; user-wide scope with a `Scope` field; all five tools in v1; shadcn default tokens.
- Skills: view, delete, update only. "Update" means pulling a newer version from a known upstream
  (lock-file GitHub source); plugin skills update with their plugin; hand-made skills cannot be
  updated.
- Update checks on demand plus when the UI opens (if stale); full CLI and UI parity; approach A;
  JSON files.
- Stack: Go, hexagonal architecture, a CLI framework; React, shadcn/ui, TanStack Table, Query and
  Router.
- Repo identity:
  - Module `github.com/ibrahimsn98/artio`, license **GPL-3.0**.
  - Micro commits with author and committer `ibrahim <ibrahimsn98@gmail.com>`. The qfroot identity
    applies only to Qualflare repos. No AI attribution.
- Platforms: **macOS and Linux only** (no Windows builds in v1).

## Architecture (hexagonal)

```
cmd/artio/main.go                 composition root: wires adapters into services, runs cobra
internal/domain/                  entities + value objects + domain errors (no I/O, no deps)
internal/app/                     use cases (services) and the port interfaces they need
  port/                           ToolAdapter + resource ports, SettingsStore, UpdateCache, UpdateSource, Clock
  tools.go marketplaces.go plugins.go skills.go mcp.go updates.go settings.go
internal/adapter/
  cli/                            cobra commands (driving)
  httpapi/                        REST handlers, middleware, SPA serving (driving)
  tool/                           one package per tool (driven)
    claudecode/ codex/ omp/ opencode/ pi/     reader.go, mutator.go, adapter.go, testdata/
    shared/                       claude-format marketplace and plugin parsing (reused by OMP), SKILL.md parsing
  store/jsonfile/                 SettingsStore + UpdateCache (driven)
  remote/                         git ls-remote / shallow fetch, npm registry client (driven)
internal/platform/                cross-cutting helpers used by adapters only:
  execx/                          CommandRunner interface + os/exec impl (timeout, env, output capture)
  fsx/                            atomic write (temp + fsync + rename, mode kept), .bak, change detection (hash before/after)
  jsonedit/                       comment- and order-preserving JSON/JSONC patching (tailscale/hujson)
  tomledit/                       comment- and order-preserving TOML table/key edits
web/                              Vite React app; web/embed.go embeds web/dist
api/openapi.yaml                  HTTP contract (source of truth for Go server + TS client types)
```

Rules: `domain` imports nothing internal. `app` imports `domain` and `port` only. Adapters implement
ports. Only `cmd/artio` knows concrete types.

### Domain (key types)

- `ToolID`: `claude-code | codex | omp | opencode | pi`.
- `Tool{ID, Name, Detected, ConfigDir, Binary, Version, Capabilities}`.
- `Capabilities`: for each `ResourceKind` (marketplace, plugin, skill, mcp) and `Action` (list, add,
  remove, enable, disable, update, view) gives `{Supported bool, Via: cli|file, Command string}`.
  The UI shows `Command` in confirm dialogs ("This will run: `claude plugin update foo@bar`").
- `Marketplace{Name, Source{Type: github|git|url|local, Value}, Location, LastUpdated, AutoUpdate}`.
- `Plugin{ID "name@mkt", Name, Marketplace, Version, CommitSHA, Enabled, InstalledAt, UpdatedAt, Scope}`
  and `CatalogEntry{Name, Marketplace, Description, Version, Installed}`.
- `Skill{Name, Description, Path, Origin: user|plugin(id)|shared-installer(source,commit)|system, Symlink, Target, ReadOnly, Scope}`.
  - Delete of a symlink removes the link only.
  - Plugin and system skills are read-only.
  - Shared-installer skills warn that an update affects every tool that links them.
- `MCPServer{Name, Transport: stdio|http|sse|ws, Command, Args, Env, URL, Headers, Enabled *bool, Extra map, Scope}`.
  - `Extra` round-trips tool-specific keys (e.g. `startup_timeout_sec`, `alwaysLoad`).
- `UpdateStatus{Kind, Ref, Current, Latest, State: up-to-date|available|unknown|error, CheckedAt, Err}`.
- Errors: `ErrNotSupported`, `ErrNotFound`, `ErrConflict` (file changed during edit),
  `ErrToolNotDetected`, `ErrCommandFailed{Cmd, ExitCode, Stderr}`.

### Ports

- `ToolAdapter{ Info(ctx) Tool; Marketplaces() MarketplacePort; Plugins() PluginPort; Skills() SkillPort; MCP() MCPPort }`.
  - Each accessor returns nil when unsupported. Ports are small and resource-specific (interface
    segregation).
- `UpdateSource`: latest version for a git source (`ls-remote`, or a shallow fetch into
  `~/.cache/artio/git/` to read `marketplace.json`) and for an npm package (registry `/latest`).
  Checks never touch tool files.
- `SettingsStore`: `~/.config/artio/config.json` (honours `XDG_CONFIG_HOME`). Holds the port,
  per-tool overrides (config dir, binary path, disabled), and the update staleness window.
  A saved change (`config set`, `PUT /settings`) rebuilds the tool adapters at once, so a running
  server picks it up. Only a port change waits for the next `artio serve`.
- `UpdateCache`: `~/.cache/artio/updates.json` (honours `XDG_CACHE_HOME`). Disposable.

### Write path rules (all tools)

0. **Two kinds of change.**
   - *Fetching* changes download or replace code: marketplace add/update, plugin
     install/uninstall/update, skill update. These are **CLI-only** and never reimplemented (that
     would be approach B). With no CLI command for the action, the capability is unsupported, or it
     is composed from CLI commands the tool does have.
   - *Config* changes only edit settings: enable/disable, MCP CRUD, skill delete, OpenCode's
     `plugin` array (OpenCode installs npm plugins itself at startup). These use the CLI if it has
     the command, otherwise a direct file edit.
1. If the tool's CLI has the command: run it via `execx` with timeout (default 2 min), `--scope user`
   where relevant, and non-interactive flags. A non-zero exit maps to `ErrCommandFailed`, with stderr
   shown to the user.
2. Otherwise edit the file:
   - read it and hash it;
   - patch it with `jsonedit` or `tomledit`;
   - re-hash just before writing and fail with `ErrConflict` if the file changed;
   - write `<file>.artio.bak`, then atomic-replace, keeping the file mode.
   - Where the tool keeps a sibling `<file>.lock`, take an exclusive advisory `flock` on it during
     the edit (OMP's are persistent empty files, so flock-style) using `gofrs/flock`.
   - `.bak` files are written for direct edits only, not for CLI-backed changes.
   - There is no running-process detection. After a change, the UI notes "restart `<tool>` to pick
     it up".
3. MCP edit with Claude's CLI is `remove` + `add-json` (no edit command exists). The adapter keeps
   the unmasked original in memory and re-adds it if the add fails.
4. A binary is resolved from the settings override, then PATH, then known locations (Codex inside
   ChatGPT.app). With no binary, CLI-backed actions report "needs `<tool>` CLI" and file-backed
   actions still work.
5. "Disable" is never emulated by deleting an entry. Where a tool has no enabled flag (e.g. MCP in
   Claude Code and OMP), enable/disable is unsupported.

### Per-tool update and install mapping (initial; each adapter's capability table is authoritative)

| Action | Claude Code | Codex | OMP | OpenCode | Pi |
|---|---|---|---|---|---|
| marketplace add/remove/update | `claude plugin marketplace …` | `codex plugin marketplace add/remove/upgrade` | `omp plugin marketplace …` | n/a | n/a |
| plugin install/uninstall | `claude plugin install/uninstall` | `codex plugin add/remove` | `omp plugin install/uninstall` | edit `plugin` array | `pi install/remove` |
| plugin enable/disable | `claude plugin enable/disable` | edit `config.toml` `enabled` | `omp plugin enable/disable` | unsupported | unsupported (verify) |
| plugin update | `claude plugin update` | `marketplace upgrade` then re-`add` | `omp plugin upgrade` | bump version pin in `plugin` array | `pi update` |
| MCP CRUD | `claude mcp add-json/remove --scope user` | `codex mcp add/remove`; edit = file | edit `mcp.json` | edit `opencode.json[c]#mcp` | unsupported |
| skill delete | file (unlink or remove dir) | file (not `.system`) | file | file | file |
| skill update | via plugin; shared-installer skills via the `skills` CLI (`npx skills update`, Node required) | same | same | same | same |

### Update checks

- They use the system `git` binary, so the user's credential helpers and SSH config apply.
  - Local-path sources compare against the local dir, with no network.
  - URL sources use an HTTP GET.
- Per-source timeout is 15s, with bounded parallelism (4).
- An auth failure, an unreachable host or a missing version gives `State: unknown` with the error,
  never a failed check.

### Secrets

- MCP secrets are masked (`••••••`) in API responses and CLI output by default: env and headers
  values, plus tool-specific secret fields that adapters declare (e.g. OAuth client secrets, auth
  tokens). Each adapter declares the top-level keys of a server's `extra` that hold secrets, and
  every string under those keys is masked, in nested objects and arrays too.
  - `GET …/mcp-servers/{name}?reveal=true` and `--show-secrets` show them.
  - On edit, a masked value sent back unchanged means "keep the existing value" (in `extra`, the
    value at the same path). A mask with no stored value there is rejected.

## Driving adapters

### CLI (cobra)

```
artio serve [--port N] [--no-open]             start UI (default 127.0.0.1:7777, next free port if busy)
artio tools                                    detected tools + capability matrix
artio marketplace list|add|remove|update       --tool <id>
artio plugin list [--available]|install|uninstall|enable|disable|update [--all]
artio skill list|show|delete|update [--all]
artio mcp list|show|add|edit|remove|enable|disable
artio update check [--tool <id>] [--all]       refresh cache, print available updates
artio update list [--tool <id>] [--all]        print the cached report (no network), noting staleness
artio config path|get|set
artio version
global: --tool <id> (required for writes; lists default to all tools), --output table|json, --yes, --no-color
```

- Destructive actions confirm unless `--yes` is given.
- `--output json` uses the same DTOs as the HTTP API. `update check` and `update list` print the
  whole report, as `GET /updates` does; `--tool` narrows only the table.
- A settings file that fails to load fails closed: every command except `config`, `version`,
  `help` and shell completion (`serve` included) refuses to run, naming the file's error, and exits
  with 2 like other invalid input. A tool the settings disable is reported as disabled
  (`tools.<id>.disabled`), exit 3.

### HTTP API (REST, `/api/v1`, OpenAPI 3.1, errors as RFC 9457 problem+json)

- `GET /tools`
- `/tools/{tool}/marketplaces`
  - `GET`, `POST`
  - `DELETE /{name}`
  - `POST /{name}/update`
- `/tools/{tool}/plugins`
  - `GET`, `POST`
  - `GET /catalog` (available plugins from marketplace catalogs)
  - `DELETE /{id}`
  - `POST /{id}/{enable|disable|update}`
- `/tools/{tool}/skills`
  - `GET`
  - `GET /{name}`, `DELETE /{name}`
  - `POST /{name}/update`
- `/tools/{tool}/mcp-servers`
  - `GET`, `POST`
  - `GET /{name}`, `PUT /{name}`, `DELETE /{name}`
  - `POST /{name}/{enable|disable}`
- `GET /updates`, `POST /updates/check`
- `GET /settings`, `PUT /settings`
- Mutations are synchronous, with the 2-minute timeout. The response includes the command run and
  its output tail.
- The server is built on stdlib `net/http` routing (Go 1.22+ patterns). Handlers are generated with
  `oapi-codegen` (strict server, std-http).

### Local security

- Bind to `127.0.0.1` only.
- A random 256-bit token is created per launch and printed and opened as `/auth?token=…`. The login
  link works once: it exchanges the token for a separate random session cookie
  (`HttpOnly; SameSite=Strict`), then redirects to `/`. Reopening it in the same browser redirects to
  `/`; a second browser needs a restart of `artio serve`.
- The cookie is named `artio_session_<port>` after the bound port. Browsers scope cookies by host,
  not port, so two servers on `127.0.0.1` would otherwise overwrite each other's session.
- Every `/api` request requires the cookie.
- Host header allowlist: `127.0.0.1:<port>` and `localhost:<port>`. This blocks DNS rebinding.
- Non-GET requests must carry a matching `Origin` header.
- The token lives only for that launch and is never persisted. Restarting `artio serve` prints a new
  URL.
- Dev mode exists only behind a `dev` build tag, so release binaries cannot enable it.
  - In dev mode the Vite origin (`localhost:5173`) is added to the Host and Origin allowlists.
  - A session is still required. `artio serve --dev` prints a second single-use login link for the
    Vite URL, with its own token. It mints its own session cookie, set through Vite's proxy, which
    forwards the cookie on every `/api` request.

## Web UI

- **Stack:**
  - Vite, React, TypeScript (strict), pnpm.
  - Tailwind v4 and shadcn/ui with default tokens (neutral; light, dark and system modes).
  - TanStack Router (file-based, typed search params), TanStack Query, TanStack Table.
  - `openapi-typescript` + `openapi-fetch` for a typed client.
  - Biome for lint and format; Vitest, Testing Library and MSW for tests.
- **Routes:**
  - `/` overview
  - `/tools/$toolId/$tab`, where tab is `marketplaces | plugins | skills | mcp`. Table filters and
    sort live in search params, so they can be linked.
  - `/updates`
  - `/settings`
- **Layout sketch (tool page):**

```
┌ artio ─────────────┬───────────────────────────────────────────────────────────┐
│ Overview           │ Claude Code  ~/.claude · v2.x          [Check updates] ◐ │
│ Updates (3)        │ [Marketplaces] [Plugins] [Skills] [MCP servers]          │
│ ─ Tools ─          │ 🔍 search…   Status ▾  Marketplace ▾  ☐ updates only     │
│ ● Claude Code      │ Name            Marketplace   Version  Enabled  Update   │
│ ● Codex            │ feature-dev     official      1.0.1    ●on      —     ⋯ │
│ ● OMP              │ superpowers     official      7.0.2    ○off     7.1.0 ⋯ │
│ ○ OpenCode (n/a)   │ …                                         [+ Install]    │
│ ○ Pi (n/a)         │                                                           │
│ Settings           │                                                           │
└────────────────────┴───────────────────────────────────────────────────────────┘
```

- Tools that aren't detected appear dimmed, with how artio looked for them.
- Unsupported tabs show an empty state: "Pi doesn't support MCP servers."
- Row actions live in a `⋯` menu.
- Writes open a confirm dialog that shows the exact command or file artio will touch.
- Skill view is a side sheet with frontmatter and rendered markdown.
- The MCP form switches fields by transport (stdio: command, args, env; http/sse: url, headers).
  Secrets are masked, with a reveal toggle.
- Query keys: `['tools']`, `['tool', id, kind]`, `['updates']`. Mutations invalidate the affected key.
- Opening the app calls `POST /updates/check` when the cache is stale.

## Quality and project hygiene

- **TDD throughout:**
  - Domain and service tests use fake ports.
  - Each tool adapter is tested against fixture trees in `testdata/`, copied to `t.TempDir()`.
  - Golden-file tests prove that edits keep comments, key order, unknown keys and file mode.
  - A fake `CommandRunner` asserts the exact CLI argv.
  - HTTP tests use `httptest`, including the auth, Host and Origin middleware.
  - CLI tests execute cobra commands against fake services.
  - Web tests use Vitest and MSW.
- **Tooling:**
  - `Makefile` targets: `gen` (oapi-codegen + openapi-typescript), `web` (pnpm build), `build`
    (embeds `web/dist`), `test`, `lint` (golangci-lint + biome).
  - A dev mode where Vite proxies `/api` to `artio serve --dev`.
- **OSS:** README (install, usage, screenshots), CONTRIBUTING ("adding a tool adapter" guide),
  CODE_OF_CONDUCT, SECURITY, LICENSE, `.editorconfig`, issue and PR templates.
- **CI:** GitHub Actions running lint, test and build on `ubuntu-latest` and `macos-latest`.
  GoReleaser builds darwin and linux binaries for amd64 and arm64.
- **Commits:** Conventional Commits, one logical change each. Author and committer set explicitly;
  never any AI trailer.

## Calls I made (user can override)

- Framework and library choices:
  - cobra for the CLI.
  - stdlib `net/http` with oapi-codegen, rather than a router framework.
  - OpenAPI-first contract.
  - Biome over ESLint and Prettier.
  - hujson for JSON edits.
- Default port 7777; a 6-hour staleness window; a 2-minute command timeout.
- Synchronous mutations (no streaming logs) in v1.
- One `.artio.bak` per edited file (overwritten each time).

## Left to the builder

- Exact TOML editing strategy for Codex, as long as golden tests prove comments and order survive.
- Which Codex, OpenCode and Pi actions have CLI commands; verify each against `--help` or docs and
  record it in that adapter's capability table.
- How to derive "latest" for plugins without a `version` (compare `gitCommitSha` with the remote).
- Component and package naming inside each layer.

## After approval: order of work

1. Narrow the global commit-identity rule in `~/.claude/CLAUDE.md`: qfroot applies **only to
   Qualflare repositories**; every other repo uses `ibrahimsn98@gmail.com`. The user asked for this.
2. Copy this design to `docs/superpowers/specs/2026-12-16-artio-design.md` and commit it by path.
3. Invoke `superpowers:writing-plans` to turn the milestones below into a task-level, test-first plan
   in `docs/superpowers/plans/`.
4. Build. Each milestone is a series of micro commits (Conventional Commits).

Milestones:
- **M0, bootstrap:**
  - `go.mod`, GPL-3.0 `LICENSE`, README skeleton
  - `.editorconfig`, `.gitignore`
  - `Makefile`, `.golangci.yml`, CI workflow
- **M1:** domain types and errors; port interfaces; app services tested with fake ports.
- **M2, platform helpers:** `fsx` (atomic write, `.bak`, hash conflict), `jsonedit` (hujson),
  `tomledit`, `execx`, flock.
- **M3:** `store/jsonfile` (settings and update cache, XDG paths).
- **M4, tool adapters**, one per sub-milestone, each with fixtures and golden tests: `shared`
  Claude-format parsing, then Claude Code, then OMP, then Codex, then OpenCode, then Pi.
- **M5:** `remote` (git ls-remote / shallow fetch, npm registry) and `UpdateService`.
- **M6:** cobra CLI with table and JSON output, confirmations, `--yes`.
- **M7:** `api/openapi.yaml`, oapi-codegen strict server, handlers, security middleware, embedded SPA.
- **M8, web UI:**
  - Vite + shadcn init (default tokens), router, query, typed client
  - shell layout, overview, tool tabs with tables
  - dialogs, updates page, settings page
- **M9:** GoReleaser (darwin and linux), README with screenshots, CONTRIBUTING with an "add a tool
  adapter" guide.

## Verification (end-to-end)

1. `make lint test` is green: Go race tests, web unit tests.
2. Point `artio --config-dir` overrides at fixture homes and run `artio tools`,
   `artio plugin list --output json` and `artio mcp list` for each of the five tools; compare
   with golden output.
3. Real machine, read-only: `artio tools` detects Claude Code, Codex and OMP, and lists counts that
   match the files above.
4. Real machine, reversible writes: add a throwaway MCP to OMP, edit it, disable it, remove it.
   `diff` `mcp.json` against the `.bak` to confirm no unrelated change. Then
   `artio plugin disable/enable` on a Claude plugin and confirm `settings.json#enabledPlugins`
   matches.
5. `artio serve`, then in a browser:
   - The tool pages load and the tables filter.
   - The confirm dialog shows the exact command.
   - A request without the cookie, with a foreign Origin, or with a bad Host gets 401 or 403
     (checked with curl).
6. `artio update check` lists real available updates; apply one Claude plugin update through the UI.
