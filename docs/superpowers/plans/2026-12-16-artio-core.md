# artio Core (Go: domain, adapters, CLI, HTTP API) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a single `artio` Go binary that lists and changes marketplaces, plugins, skills and MCP
servers for Claude Code, Codex, OMP, OpenCode and Pi. It exposes the same operations through a CLI and
a localhost REST API.

**Architecture:**
- Hexagonal. `internal/domain` holds pure types. `internal/app` holds use cases plus the port
  interfaces they need.
- One driven adapter per tool reads each tool's files directly. Changes go through the tool's own
  CLI, or a safe direct file edit where the tool has no command.
- The CLI (cobra) and the HTTP API (oapi-codegen strict server on stdlib `net/http`) are two driving
  adapters over the same services.

**Tech Stack:**
- Go 1.27, cobra, oapi-codegen v2
- tailscale/hujson, pelletier/go-toml/v2, gofrs/flock, go.yaml.in/yaml/v3
- golang.org/x/mod/semver, golang.org/x/sync/errgroup

**Spec:** `docs/superpowers/specs/2026-12-16-artio-design.md`. Read it before any task. It holds
the recon table of each tool's files and the per-tool action mapping.

**Companion plan:** `docs/superpowers/plans/2026-12-16-artio-web-ui.md` (web UI and release). It
starts after Task 22 of this plan.

## Global Constraints

- Module `github.com/ibrahimsn98/artio`; `go 1.27` in `go.mod`; `CGO_ENABLED=0` builds; license
  GPL-3.0.
- Platforms: macOS and Linux only.
- Commits:
  - Conventional Commits, one logical change each, staged by path.
  - Author and committer `ibrahim <ibrahimsn98@gmail.com>` (set as repo-local git config in Task 1).
  - Never add `Co-Authored-By`, "Generated with" or any AI trailer.
- Layering, enforced by `depguard` in `.golangci.yml`:
  - `internal/domain` imports no internal package.
  - `internal/app/...` imports only `domain` and `app/port`.
  - Only `cmd/artio` imports concrete adapters.
- Dependencies allowed beyond stdlib:
  - cobra, hujson, go-toml/v2, gofrs/flock, go.yaml.in/yaml/v3, x/mod, x/sync
  - oapi-codegen runtime, `github.com/google/go-cmp` (tests)
  - Anything else needs a one-line justification in the commit body.
- Defaults (exact values):
  - port `7777`
  - update staleness `6h`
  - tool command timeout `2m`
  - per-update-source timeout `15s`
  - update parallelism `4`
  - secret mask `••••••`
  - backup suffix `.artio.bak`
- artio's own files:
  - settings at `$XDG_CONFIG_HOME/artio/config.json`, falling back to `~/.config/artio/config.json`
  - update cache at `$XDG_CACHE_HOME/artio/updates.json`, falling back to `~/.cache/artio/updates.json`
- Tool CLIs run with stdin set to empty (never inherited) and with the timeout. **Never pass
  `-y/--yes` to any tool CLI.** Claude's `-y` auto-accepts marketplace-declared commands.
- Never write a file that failed to parse. Never emulate "disable" by deleting an entry.
- Tests: `go test -race ./...` must pass at every commit. Fixture trees live in each package's
  `testdata/home/` and are copied to `t.TempDir()` before use.

## Review Focus

1. **A tool's config file or key is missing** (fresh install: no `mcpServers` key, no
   `opencode.json`). Lists return empty with no error. The first write creates the key or file.
   Tests: Task 15 (`TestOMP_MCPAdd_CreatesFileWhenMissing`), Task 17
   (`TestOpenCode_MCPAdd_CreatesConfig`).
2. **A config file is malformed or hand-broken** (invalid JSON or TOML, unknown
   `installed_plugins` version). That resource returns an error naming the file. Other resources and
   tools keep working, and nothing is written. Tests: Task 8 (`TestEditFile_ParseErrorWritesNothing`),
   Task 14 (`TestClaude_InstalledPluginsUnknownVersion`).
3. **Names that need escaping or are hostile** (MCP name `a.b`, plugin `x@y`, skill name `../etc`).
   TOML keys are quoted and JSON pointers escaped. Traversal is rejected with
   `ErrInvalidArgument`. Tests: Task 10 (`TestTOML_DottedNameQuoted`), Task 13
   (`TestDeleteSkill_RejectsTraversal`), Task 15 (`TestOMP_MCPAdd_NameWithSlash`).
4. **A config file is a symlink** (dotfiles repos). An atomic write must write through to the
   target and leave the link in place. Test: Task 8 (`TestWriteFileAtomic_FollowsSymlink`).
5. **A tool CLI prompts or hangs** (e.g. `claude plugin install` asking to accept a command). Empty
   stdin plus the timeout ends it with a clear `CommandError`, so `serve` never hangs. Test: Task 7
   (`TestOSRunner_TimeoutKills`, `TestOSRunner_StdinEmpty`).
6. **Secrets leaking into argv or the UI.** Claude MCP JSON goes through stdin (`add-json <name> -`),
   never argv. `OpResult.Command` never contains env or header values. Test: Task 14
   (`TestClaude_MCPAdd_SecretsOnStdinNotArgv`).

---

## File Structure

```
cmd/artio/main.go                        composition root (settings → adapters → registry → services → cobra)
internal/buildinfo/buildinfo.go          Version/Commit/Date (ldflags)
internal/domain/                         tool.go capability.go scope.go marketplace.go plugin.go skill.go
                                         mcp.go update.go settings.go result.go errors.go (+ _test.go)
internal/app/port/port.go                ToolAdapter + resource ports, SettingsStore, UpdateCache, Clock
internal/app/registry.go                 Registry + resolve helper
internal/app/{tools,marketplaces,plugins,skills,mcp,updates,settings}.go   services
internal/app/apptest/fake.go             FakeAdapter + fake ports/stores for service, CLI and HTTP tests
internal/platform/execx/                 runner.go, execxtest/fake.go
internal/platform/fsx/                   atomic.go edit.go
internal/platform/jsonedit/jsonedit.go
internal/platform/tomledit/tomledit.go
internal/adapter/store/jsonfile/         settings.go cache.go paths.go
internal/adapter/remote/remote.go        git + HTTP + npm client
internal/adapter/tool/shared/            options.go binary.go cli.go skills.go skilllock.go claudefmt.go
                                         mcpjson.go updates.go caps.go
internal/adapter/tool/{claudecode,omp,codex,opencode,pi}/   adapter.go reader.go mutator.go updates.go testdata/home/
api/openapi.yaml                         HTTP contract
internal/adapter/apidto/                 types.gen.go (oapi-codegen models) + mapping.go (domain ⇄ dto)
internal/adapter/httpapi/                server.gen.go handlers.go errors.go security.go spa.go
internal/adapter/cli/                    root.go output.go errors.go confirm.go tools.go marketplace.go
                                         plugin.go skill.go mcp.go update.go config.go serve.go version.go
internal/e2e/e2e_test.go                 binary-level golden tests against a combined fixture home
web/embed.go                             //go:embed dist (placeholder dist/index.html until the web plan)
```

---

### Task 1: Repository bootstrap

**Files:**
- Create: `go.mod`, `LICENSE`, `README.md`, `.editorconfig`, `.gitignore`, `Makefile`,
  `.golangci.yml`, `.github/workflows/ci.yml`
- Create: `internal/buildinfo/buildinfo.go`, `internal/buildinfo/buildinfo_test.go`

**Interfaces:**
- Produces:
  - `buildinfo.Version`, `buildinfo.Commit`, `buildinfo.Date` (string vars, defaults `"dev"`,
    `"none"`, `"unknown"`), set via `-ldflags -X`
  - `buildinfo.String() string` returns `"artio <Version> (<Commit>, <Date>)"`

- [ ] **Step 1: Set the repo-local identity and verify it**

Run:
`git config user.name ibrahim && git config user.email ibrahimsn98@gmail.com && git config user.email`
Expected: `ibrahimsn98@gmail.com`

- [ ] **Step 2: `go mod init github.com/ibrahimsn98/artio`; set `go 1.27`. Add the GPL-3.0 text**
  (`curl -fsSL https://www.gnu.org/licenses/gpl-3.0.txt -o LICENSE`). Commit:
  `chore: initialize go module and GPL-3.0 license`.
- [ ] **Step 3: Add `.editorconfig`** (LF line endings; tabs for Go and Makefile; 2 spaces for
  yaml, json, ts and md) **and `.gitignore`** (`/bin/`, `/dist/`, `web/node_modules/`, `web/dist/*`
  except `web/dist/.gitkeep`, `*.artio.bak`, `coverage.out`). Commit:
  `chore: add editorconfig and gitignore`.
- [ ] **Step 4: Write a failing test.** `TestString` asserts
  `String() == "artio dev (none, unknown)"`.
- [ ] **Step 5: Run `go test ./internal/buildinfo/`.** Expected: FAIL (undefined: String).
- [ ] **Step 6: Implement `buildinfo.go`.** Run the test. Expected: PASS. Commit:
  `feat(buildinfo): add version metadata`.
- [ ] **Step 7: Add the `Makefile`.**
  - Targets: `test` (`go test -race ./...`), `lint` (`golangci-lint run`), `build`
    (`CGO_ENABLED=0 go build -ldflags "-s -w -X …/buildinfo.Version=$(VERSION) …" -o bin/artio ./cmd/artio`),
    `gen` (filled in Task 19).
  - `VERSION ?= $(shell git describe --tags --always --dirty)`.
- [ ] **Step 8: Add `.golangci.yml`** (v2 format).
  - Enable `errcheck, govet, staticcheck, revive, gosec, errorlint, depguard, gocritic`.
  - `depguard` rules encode the layering constraint above.
- [ ] **Step 9: Add `ci.yml`.** Matrix `ubuntu-latest, macos-latest`; steps: setup-go 1.27,
  `make lint test build`.
- [ ] **Step 10: Run `make test lint`.** Expected: both exit 0. Commit:
  `build: add makefile, golangci config and CI workflow`.
- [ ] **Step 11: Write the README skeleton**: name, a one-paragraph pitch, the supported tools
  table, status "under construction", and the license. Commit: `docs: add README skeleton`.

---

### Task 2: Domain — tools, scope, capabilities

**Files:** Create `internal/domain/{tool,scope,capability}.go` + `_test.go`

**Interfaces — Produces:**
```go
type ToolID string
const ( ClaudeCode ToolID = "claude-code"; Codex ToolID = "codex"; OMP ToolID = "omp"; OpenCode ToolID = "opencode"; Pi ToolID = "pi" )
func AllToolIDs() []ToolID                       // exactly: claude-code, codex, omp, opencode, pi
func ParseToolID(s string) (ToolID, error)       // unknown → wraps ErrInvalidArgument
type Tool struct { ID ToolID; Name, ConfigDir, Binary, Version string; Detected bool; Capabilities Capabilities }

type Scope string                                // ScopeUser = "user", ScopeProject = "project"

type ResourceKind string                         // KindMarketplace "marketplace", KindPlugin "plugin", KindSkill "skill", KindMCP "mcp"
type Action string                               // ActList, ActView, ActAdd, ActEdit, ActRemove, ActEnable, ActDisable, ActUpdate
type Via string                                  // ViaCLI "cli", ViaFile "file"
type Capability struct { Supported bool; Via Via; Command string } // Command: display template, e.g. "claude plugin update {id} --scope user"
type Capabilities map[ResourceKind]map[Action]Capability
func (c Capabilities) Get(k ResourceKind, a Action) Capability  // missing → zero value (Supported=false)
func (c Capabilities) Supports(k ResourceKind, a Action) bool
```
Mapping of CLI verbs to actions: plugin install → `ActAdd`, plugin uninstall → `ActRemove`,
skill delete → `ActRemove`.

- [ ] **Step 1: Write failing tests.**
  - `TestAllToolIDs_Order`: equals the slice above.
  - `TestParseToolID`: `"omp"` → `OMP`; `"vim"` → `errors.Is(err, ErrInvalidArgument)`. This
    needs `ErrInvalidArgument` from Task 3, so declare it here in `errors.go` with only that one
    sentinel.
  - `TestCapabilities_GetMissing`: an empty map returns `Supported == false` and does not panic.
- [ ] **Step 2: Run `go test ./internal/domain/`.** Expected: FAIL (undefined).
- [ ] **Step 3: Implement.** Display names: "Claude Code", "Codex", "OMP", "OpenCode", "Pi"
  (`func (id ToolID) DisplayName() string`).
- [ ] **Step 4: Run the tests.** Expected: PASS. Commit:
  `feat(domain): add tool identifiers and capability model`.

---

### Task 3: Domain — resources, errors, results, settings, updates

**Files:** Create `internal/domain/{marketplace,plugin,skill,mcp,update,settings,result,errors}.go` +
`_test.go`

**Interfaces — Produces:**
```go
// errors.go
var ErrNotSupported, ErrNotFound, ErrConflict, ErrToolNotDetected, ErrInvalidArgument, ErrReadOnly, ErrBinaryNotFound, ErrCommandFailed error
type CommandError struct { Cmd []string; ExitCode int; Stderr string }   // Error(): "<cmd joined> exited <code>: <last stderr line>"; Is(ErrCommandFailed) == true

// marketplace.go
type SourceType string // SourceGitHub "github", SourceGit "git", SourceURL "url", SourceLocal "local"
type MarketplaceSource struct { Type SourceType; Value, Ref string }
func (s MarketplaceSource) Validate() error      // github: "owner/repo"; git/url: http(s) or ssh URL; local: absolute path
type Marketplace struct { Name string; Source MarketplaceSource; Location string; LastUpdated time.Time; AutoUpdate bool; Scope Scope }

// plugin.go
type Plugin struct { ID, Name, Marketplace, Version, CommitSHA, Source string; Enabled *bool; InstalledAt, UpdatedAt time.Time; Scope Scope; ReadOnly bool }
type CatalogEntry struct { Name, Marketplace, Description, Version, Category string; Installed bool }

// skill.go
type SkillOrigin string // OriginUser "user", OriginPlugin "plugin", OriginShared "shared", OriginSystem "system"
type SkillSource struct { Repo, URL, Commit string }
type Skill struct { Name, Description, Path, Target, PluginID string; Origin SkillOrigin; Source *SkillSource; Symlink, ReadOnly bool; Enabled *bool; Scope Scope }
type SkillDetail struct { Skill; Frontmatter map[string]any; Body string }
func ValidateSkillName(name string) error        // non-empty, no "/", "\\", "..", leading "."; else ErrInvalidArgument

// mcp.go
type Transport string // TransportStdio "stdio", TransportHTTP "http", TransportSSE "sse", TransportWS "ws"
type MCPServer struct { Name string; Transport Transport; Command string; Args []string; Env map[string]string; URL string; Headers map[string]string; Enabled *bool; Extra map[string]any; Scope Scope }
const SecretMask = "••••••"
func (s MCPServer) Validate() error              // name non-empty; stdio needs Command; http/sse/ws need URL
func (s MCPServer) Masked() MCPServer            // deep copy; every Env and Headers value → SecretMask
func (s MCPServer) MergeSecrets(prev MCPServer) MCPServer // values equal to SecretMask take prev's value for the same key

// result.go
type OpResult struct { Commands [][]string; Output string; File string; RestartHint bool } // Output keeps the last 4 KiB

// update.go
type UpdateState string // StateUpToDate "up-to-date", StateAvailable "available", StateUnknown "unknown", StateError "error"
type UpdateStatus struct { Tool ToolID; Kind ResourceKind; Ref, Current, Latest string; State UpdateState; CheckedAt time.Time; Error string }
type UpdateReport struct { CheckedAt time.Time; Items []UpdateStatus }
func (r UpdateReport) Stale(now time.Time, window time.Duration) bool // zero CheckedAt → true
func (r UpdateReport) Replace(tool ToolID, items []UpdateStatus) UpdateReport // swap one tool's items; keep others

// settings.go
type Duration time.Duration                      // JSON as string "6h"; MarshalText/UnmarshalText
type ToolOverride struct { ConfigDir, Binary string; Disabled bool }
type Settings struct { Port int; UpdateStaleAfter, CommandTimeout Duration; Tools map[ToolID]ToolOverride }
func DefaultSettings() Settings                  // 7777, 6h, 2m, empty map
func (s Settings) Validate() error               // port 1..65535, durations > 0, Tools keys are known ToolIDs
```

- [ ] **Step 1: Write failing tests** (table-driven, one file per type).
  - `TestMCPServer_Masked`: env `{"K":"v"}` → `{"K":"••••••"}`; the original is unchanged.
  - `TestMCPServer_MergeSecrets`: new `{"K":"••••••","N":"x"}` + prev `{"K":"secret"}` →
    `{"K":"secret","N":"x"}`. A masked key absent from prev is kept as the mask and must make
    `Validate` fail with `ErrInvalidArgument`.
  - `TestMCPServer_Validate`: stdio with no command → error; http with no URL → error.
  - `TestValidateSkillName`: `"../etc"`, `"a/b"`, `".hidden"`, `""` are rejected; `"my-skill"` is
    accepted.
  - `TestMarketplaceSource_Validate`: `github:"owner/repo"` ok; `github:"owner"` error;
    `local:"rel/path"` error.
  - `TestUpdateReport_Stale`: zero → true; checked 5h ago with a 6h window → false; 7h ago → true.
  - `TestUpdateReport_Replace` keeps the other tools' items.
  - `TestCommandError_Is`: `errors.Is(&CommandError{…}, ErrCommandFailed)`.
  - `TestDuration_JSONRoundTrip`: `"6h"` ↔ `6*time.Hour`.
  - `TestSettings_Validate`: port `0` fails; tool key `"vim"` fails.
- [ ] **Step 2: Run `go test ./internal/domain/`.** Expected: FAIL.
- [ ] **Step 3: Implement the types above.**
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit** in three micro commits:
  - `feat(domain): add domain errors and op result`
  - `feat(domain): add marketplace, plugin, skill and mcp types`
  - `feat(domain): add settings and update report`

---

### Task 4: Ports, registry and test fakes

**Files:**
- Create: `internal/app/port/port.go`, `internal/app/registry.go`, `internal/app/registry_test.go`
- Create: `internal/app/apptest/fake.go`

**Interfaces — Produces:**
```go
// port.go
type ToolAdapter interface {
	ID() domain.ToolID
	Info(ctx context.Context) (domain.Tool, error)
	Marketplaces() MarketplacePort // nil when the tool has no marketplaces
	Plugins() PluginPort
	Skills() SkillPort
	MCP() MCPPort                  // nil when the tool has no MCP
	Updates() UpdatePort
}
type MarketplacePort interface {
	List(ctx) ([]domain.Marketplace, error)
	Add(ctx, src domain.MarketplaceSource) (domain.OpResult, error)
	Remove(ctx, name string) (domain.OpResult, error)
	Update(ctx, name string) (domain.OpResult, error)
}
type PluginPort interface {
	List(ctx) ([]domain.Plugin, error)
	Catalog(ctx) ([]domain.CatalogEntry, error)
	Install(ctx, id string) (domain.OpResult, error)
	Uninstall(ctx, id string) (domain.OpResult, error)
	SetEnabled(ctx, id string, enabled bool) (domain.OpResult, error)
	Update(ctx, id string) (domain.OpResult, error)
}
type SkillPort interface {
	List(ctx) ([]domain.Skill, error)
	Get(ctx, name string) (domain.SkillDetail, error)
	Delete(ctx, name string) (domain.OpResult, error)
	Update(ctx, name string) (domain.OpResult, error)
}
type MCPPort interface { // values unmasked; masking is the service's job
	List(ctx) ([]domain.MCPServer, error)
	Get(ctx, name string) (domain.MCPServer, error)
	Add(ctx, s domain.MCPServer) (domain.OpResult, error)
	Update(ctx, s domain.MCPServer) (domain.OpResult, error)
	Remove(ctx, name string) (domain.OpResult, error)
	SetEnabled(ctx, name string, enabled bool) (domain.OpResult, error)
}
type UpdatePort interface { Check(ctx) ([]domain.UpdateStatus, error) }
type SettingsStore interface { Load(ctx) (domain.Settings, error); Save(ctx, domain.Settings) error; Path() string }
type UpdateCache interface { Load(ctx) (domain.UpdateReport, error); Save(ctx, domain.UpdateReport) error }
type Clock interface { Now() time.Time }
```
(`ctx` means `ctx context.Context`.) Actions inside a non-nil port that the tool lacks return
`domain.ErrNotSupported`.

```go
// registry.go
type Registry struct{ /* ordered by domain.AllToolIDs */ }
func NewRegistry(adapters ...port.ToolAdapter) *Registry
func (r *Registry) Get(id domain.ToolID) (port.ToolAdapter, error) // unknown → ErrNotFound
func (r *Registry) All() []port.ToolAdapter
// resolvePort: Get adapter → Info → !Detected ⇒ ErrToolNotDetected → pick(adapter) nil ⇒ ErrNotSupported
func resolvePort[P any](ctx context.Context, r *Registry, id domain.ToolID, pick func(port.ToolAdapter) P) (P, error)
```
`apptest`:
- `FakeAdapter` has exported fields `Tool domain.Tool` and `MarketplacesPort`, `PluginsPort`,
  `SkillsPort`, `MCPPort`, `UpdatesPort` (any may be nil).
- Fakes `FakeMCP`, `FakePlugins`, `FakeMarketplaces`, `FakeSkills` and `FakeUpdates` hold
  in-memory slices and record calls in `Calls []string`.
- Also `FakeSettingsStore`, `FakeUpdateCache` and `FixedClock{T time.Time}`.

- [ ] **Step 1: Write failing tests.**
  - `TestRegistry_AllOrdered`: adapters registered in reverse order come back in `AllToolIDs`
    order.
  - `TestResolvePort_NotDetected` → `ErrToolNotDetected`.
  - `TestResolvePort_NilPort` → `ErrNotSupported`.
  - `TestRegistry_GetUnknown` → `ErrNotFound`.
- [ ] **Step 2: Run `go test ./internal/app/...`.** Expected: FAIL.
- [ ] **Step 3: Implement the ports, registry and fakes.** In `resolvePort`, check for a nil
  interface with `any(p) == nil`.
- [ ] **Step 4: Run the tests.** Expected: PASS. Commit: `feat(app): add ports, registry and test fakes`.

---

### Task 5: App services — tools, marketplaces, plugins, skills, MCP, settings

**Files:** Create `internal/app/{app,tools,marketplaces,plugins,skills,mcp,settings}.go` + `_test.go`

**Interfaces — Produces:**
```go
type App struct { Tools *ToolService; Marketplaces *MarketplaceService; Plugins *PluginService; Skills *SkillService; MCP *MCPService; Updates *UpdateService; Settings *SettingsService }
func New(reg *Registry, settings port.SettingsStore, cache port.UpdateCache, clock port.Clock) *App

func (s *ToolService) List(ctx) ([]domain.Tool, error)                 // all tools, detected or not
func (s *ToolService) Get(ctx, id domain.ToolID) (domain.Tool, error)

func (s *MarketplaceService) List(ctx, id) ([]domain.Marketplace, error)
func (s *MarketplaceService) Add(ctx, id, src domain.MarketplaceSource) (domain.OpResult, error) // src.Validate first
func (s *MarketplaceService) Remove(ctx, id, name string) (domain.OpResult, error)
func (s *MarketplaceService) Update(ctx, id, name string) (domain.OpResult, error)

func (s *PluginService) List(ctx, id) ([]domain.Plugin, error)
func (s *PluginService) Catalog(ctx, id) ([]domain.CatalogEntry, error)
func (s *PluginService) Install / Uninstall / Update(ctx, id, pluginID string) (domain.OpResult, error)
func (s *PluginService) SetEnabled(ctx, id, pluginID string, enabled bool) (domain.OpResult, error)
func (s *PluginService) UpdateAll(ctx, id) ([]domain.OpResult, error)  // plugins with StateAvailable in the cached report; stops at first error, returns results so far

func (s *SkillService) List(ctx, id) ([]domain.Skill, error)
func (s *SkillService) Get(ctx, id, name string) (domain.SkillDetail, error)        // ValidateSkillName first
func (s *SkillService) Delete(ctx, id, name string) (domain.OpResult, error)        // ValidateSkillName; ReadOnly skill → ErrReadOnly
func (s *SkillService) Update(ctx, id, name string) (domain.OpResult, error)
func (s *SkillService) UpdateAll(ctx, id) ([]domain.OpResult, error)                // skill items StateAvailable in cached report

func (s *MCPService) List(ctx, id, reveal bool) ([]domain.MCPServer, error)          // reveal=false → Masked()
func (s *MCPService) Get(ctx, id, name string, reveal bool) (domain.MCPServer, error)
func (s *MCPService) Add(ctx, id, srv domain.MCPServer) (domain.OpResult, error)     // Validate; name exists → ErrConflict
func (s *MCPService) Update(ctx, id, srv domain.MCPServer) (domain.OpResult, error)  // Get prev (unmasked) → MergeSecrets → Validate → port.Update
func (s *MCPService) Remove(ctx, id, name string) (domain.OpResult, error)
func (s *MCPService) SetEnabled(ctx, id, name string, enabled bool) (domain.OpResult, error)

func (s *SettingsService) Get(ctx) (domain.Settings, error)
func (s *SettingsService) Put(ctx, st domain.Settings) error                          // Validate then Save
func (s *SettingsService) Set(ctx, key, value string) error                           // keys: port, update_stale_after, command_timeout, tools.<id>.config_dir|binary|disabled
func (s *SettingsService) Path() string
```
- Every mutating method first checks `Info().Capabilities.Supports(kind, action)`. If it is
  unsupported, return `ErrNotSupported` without calling the port.
- Every successful mutation sets `RestartHint = true` on the result.

- [ ] **Step 1: Write failing tests** (against the `apptest` fakes):
  - `TestMCPService_ListMasksByDefault` / `…_RevealShowsValues`
  - `TestMCPService_UpdateMergesMaskedSecrets`: prev env `K=secret`; update sends `K=••••••` → the
    fake port receives `K=secret`.
  - `TestMCPService_AddDuplicateConflict` → `ErrConflict`
  - `TestPluginService_UnsupportedCapabilityNotCalled`: capability missing → `ErrNotSupported` and
    the fake's `Calls` is empty
  - `TestSkillService_DeleteReadOnly` → `ErrReadOnly`
  - `TestSkillService_GetRejectsTraversal` (`"../x"`) → `ErrInvalidArgument`
  - `TestMarketplaceService_AddValidatesSource`
  - `TestSettingsService_SetKeys`: `port=8080`, `tools.codex.binary=/x`, `update_stale_after=1h`;
    unknown key → `ErrInvalidArgument`
  - `TestMutation_SetsRestartHint`
  - `TestPluginService_UpdateAllUsesCachedReport`: the fake cache has one available plugin and one
    up-to-date plugin → `Update` is called once
- [ ] **Step 2: Run `go test ./internal/app/`.** Expected: FAIL.
- [ ] **Step 3: Implement the services.** Use `resolvePort` for port access. The capability check
  is one private helper, `requireCap(ctx, id, kind, action) error`.
- [ ] **Step 4: Run the tests.** Expected: PASS.
- [ ] **Step 5: Commit, one per service file:** `feat(app): add tool service`,
  `feat(app): add marketplace service`, etc.

---

### Task 6: UpdateService

**Files:** Create `internal/app/updates.go`, `internal/app/updates_test.go`

**Interfaces — Produces:**
```go
func (s *UpdateService) Report(ctx) (domain.UpdateReport, bool /*stale*/, error)     // cached report + Stale(now, settings.UpdateStaleAfter)
func (s *UpdateService) Check(ctx, ids ...domain.ToolID) (domain.UpdateReport, error) // empty ids → all detected tools
func (s *UpdateService) CheckIfStale(ctx) (domain.UpdateReport, bool /*checked*/, error)
```
- `Check` runs each tool's `Updates().Check` concurrently (`errgroup`).
- If one tool's `Check` returns an error, that tool gets a single
  `UpdateStatus{Kind:"", State: StateError, Error: err.Error()}`. Other tools are unaffected and
  `Check` itself returns nil.
- Each tool's items are merged with `Replace`. `CheckedAt` is set to `clock.Now()`, then the report
  is saved.

- [ ] **Step 1: Write failing tests.**
  - `TestUpdateService_CheckMergesAndSaves`: two fake tools → the saved report has both, with
    `CheckedAt == clock`.
  - `TestUpdateService_OneToolErrorIsolated`.
  - `TestUpdateService_CheckSubsetKeepsOthers`.
  - `TestUpdateService_CheckIfStale`: fresh → not checked; stale → checked.
  - `TestUpdateService_SkipsUndetected`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(app): add update service`.

---

### Task 7: execx — command runner

**Files:**
- Create: `internal/platform/execx/runner.go`, `runner_test.go`
- Create: `internal/platform/execx/execxtest/fake.go`

**Interfaces — Produces:**
```go
type Cmd struct { Path string; Args []string; Env []string; Stdin string; Dir string; Timeout time.Duration }
type Result struct { Stdout, Stderr string; ExitCode int }
type ExitError struct { Cmd []string; ExitCode int; Stderr string } // returned for non-zero exit and for timeout (ExitCode -1, Stderr "timed out after <d>")
type Runner interface { Run(ctx context.Context, c Cmd) (Result, error) }
type OSRunner struct{}                                    // stdin from c.Stdin (empty → empty reader, never os.Stdin); Env appended to os.Environ(); kills the process group on timeout
// execxtest
type Call struct { Path string; Args []string; Stdin string }
type Fake struct { Calls []Call; Responses []FakeResponse } // pops responses in order; with no response left, returns Result{}
type FakeResponse struct { Result execx.Result; Err error }
```
- [ ] **Step 1: Write failing tests.**
  - `TestOSRunner_Success`: runs `sh -c 'echo hi'` and gets stdout `"hi\n"`.
  - `TestOSRunner_NonZero`: `sh -c 'echo bad >&2; exit 3'` → `*ExitError{ExitCode:3}` with
    Stderr `"bad\n"`.
  - `TestOSRunner_TimeoutKills`: `sleep 5` with a 100ms timeout returns within 1s as an
    `*ExitError` with ExitCode -1.
  - `TestOSRunner_StdinEmpty`: `cat` with empty Stdin exits 0 immediately.
  - `TestOSRunner_StdinPassed`: `cat` with Stdin `"x"` → `"x"`.
- [ ] **Step 2: Run `go test ./internal/platform/execx/`.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `exec.CommandContext` with `SysProcAttr{Setpgid:true}` and a `Cancel` that kills `-pid`.
  - `WaitDelay` of 2s.
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(platform): add command runner with timeout and fake`.

---

### Task 8: fsx — atomic writes and guarded edits

**Files:** Create `internal/platform/fsx/{atomic,edit}.go` + `_test.go`

**Interfaces — Produces:**
```go
var ErrConflict = errors.New("file changed during edit")
var ErrParse   // wrapper type: type ParseError struct{ Path string; Err error }
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error // resolves symlinks first; temp file in the target's dir; fsync; rename; keeps the existing mode, else perm
func Backup(path string) (string, error)                               // copies to path+".artio.bak" (overwrites); missing source → "", nil
type EditOptions struct { LockPath string; CreateIfMissing []byte; Perm os.FileMode }
// EditFile: read+sha256 → edit(content) → (flock LockPath if non-empty) → re-read+sha256 → mismatch ⇒ ErrConflict → Backup → WriteFileAtomic.
// A missing file with CreateIfMissing == nil → fs.ErrNotExist.
// edit returning *ParseError (or any error) ⇒ nothing written.
func EditFile(path string, opts EditOptions, edit func(old []byte) ([]byte, error)) error
```
- [ ] **Step 1: Write failing tests.**
  - `TestWriteFileAtomic_KeepsMode`: an existing file with mode 0600 still has 0600 after the
    write.
  - `TestWriteFileAtomic_FollowsSymlink`: `link → real/file.json`. After the write, `link` is still
    a symlink and `real/file.json` has the new content.
  - `TestBackup_Overwrites`.
  - `TestEditFile_ConflictWhenChanged`: the edit func modifies the file on disk as a side effect →
    `ErrConflict`, and the file keeps the side-effect content.
  - `TestEditFile_ParseErrorWritesNothing`: the edit returns a `*ParseError` → the file is
    byte-identical and no `.bak` exists.
  - `TestEditFile_CreatesWhenMissing`.
  - `TestEditFile_TakesLock`: hold `flock` on LockPath in the test → `EditFile` blocks until it is
    released (assert with a 200ms timer and a goroutine).
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** Use `filepath.EvalSymlinks` and `gofrs/flock` (`Lock()`, which
  blocks).
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(platform): add atomic file writes and guarded edits`.

---

### Task 9: jsonedit — format-preserving JSON/JSONC patches

**Files:** Create `internal/platform/jsonedit/jsonedit.go`, `jsonedit_test.go`, `testdata/*.golden`

**Interfaces — Produces:**
```go
type Doc struct{ /* hujson.Value */ }
func Parse(b []byte) (*Doc, error)               // JSONC allowed (comments, trailing commas)
func (d *Doc) Get(ptr string, out any) (bool, error) // RFC 6901 pointer; false if absent
func (d *Doc) Set(ptr string, v any) error       // creates missing parent objects; replaces existing values in place
func (d *Doc) Remove(ptr string) error           // absent → nil
func (d *Doc) Bytes() []byte
func Pointer(tokens ...string) string            // escapes "~"→"~0", "/"→"~1"
```
Output rules, proven by golden tests:
- (a) Bytes outside the changed member are identical.
- (b) Comments and key order survive.
- (c) Inserted members use the file's detected indent unit (2 spaces, 4 spaces or a tab) at the
  correct depth. A new key is appended as the last member of its parent object.

- [ ] **Step 1: Write failing tests** (golden files in `testdata/`).
  - `TestSet_InsertNestedPreservesFormatting`: input is a 2-space file with a comment and three
    keys; `Set("/mcpServers/new", map{"command":"x"})` → matches `insert.golden`.
  - `TestSet_ReplaceKeepsSiblings`.
  - `TestRemove_LastMemberNoTrailingComma`.
  - `TestPointer_EscapesSlash`: `Pointer("mcpServers","a/b") == "/mcpServers/a~1b"`.
  - `TestParse_Invalid` → error.
  - `TestSet_TabIndentedFile`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement on `tailscale/hujson`.**
  - Patch with `Value.Patch` using JSON-Patch ops.
  - For inserted values, pre-render with `json.MarshalIndent` using the detected unit and the
    member depth, then set the hujson `Extra` whitespace so the member starts on its own line.
  - Never call `Format()` on the whole document.
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(platform): add format-preserving JSON editor`.

---

### Task 10: tomledit — comment-preserving TOML table edits

**Files:** Create `internal/platform/tomledit/tomledit.go`, `tomledit_test.go`, `testdata/*.golden`

**Interfaces — Produces:**
```go
type Doc struct{ /* source lines + parsed header index */ }
func Parse(b []byte) (*Doc, error)                               // validates with go-toml/v2; error → caller wraps in fsx.ParseError
func (d *Doc) SetKey(table []string, key string, v any) error    // replaces the "key = …" line inside [table]; else inserts after the header; missing table → appended
func (d *Doc) ReplaceTable(table []string, v map[string]any) error // replaces [table] and its [table.*] subtables in place; missing → appended at end; nested maps become subtables
func (d *Doc) RemoveTable(table []string) error                  // removes [table] and [table.*] blocks; absent → nil
func (d *Doc) Bytes() ([]byte, error)                            // re-validates with go-toml/v2
func HeaderKey(parts ...string) string                           // bare if [A-Za-z0-9_-]+, else a basic quoted string
```
Header matching normalizes quoting and whitespace: `[plugins."a@b"]` == `[ plugins . "a@b" ]`.
Values are rendered with `go-toml/v2` `Marshal` of a single-key map, so string escaping is correct.

- [ ] **Step 1: Write failing tests** (inputs copied from the real `~/.codex/config.toml` shape,
  with a comment added).
  - `TestSetKey_TogglePluginEnabled`: `[plugins."browser@openai-bundled"] enabled = true` →
    `false`; every other line is identical.
  - `TestReplaceTable_MCPWithEnvSubtable`: replaces `[mcp_servers.node_repl]` and its
    `[mcp_servers.node_repl.env]` → matches the golden file; the comment above the next table
    survives.
  - `TestRemoveTable_RemovesSubtables`.
  - `TestTOML_DottedNameQuoted`: `ReplaceTable([]string{"mcp_servers","a.b"}, …)` writes
    `[mcp_servers."a.b"]`, and `Parse` of the result reads the key `a.b`.
  - `TestParse_Invalid`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  - Line-based block editing: index the header lines; a block runs to the next header.
  - Tokenize header keys by handling bare, basic-quoted and literal-quoted parts.
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(platform): add comment-preserving TOML editor`.

---

### Task 11: JSON file stores (settings, update cache)

**Files:** Create `internal/adapter/store/jsonfile/{paths,settings,cache}.go` + `_test.go`

**Interfaces — Produces:**
```go
func DefaultPaths(getenv func(string) string, home string) (configFile, cacheFile string)
func NewSettingsStore(path string) *SettingsStore // implements port.SettingsStore; missing file → DefaultSettings(); unknown JSON fields ignored; Save: mkdir 0755 + fsx.WriteFileAtomic 0644, 2-space indent, trailing newline
func NewUpdateCache(path string) *UpdateCache     // implements port.UpdateCache; missing or corrupt → empty report (a corrupt cache is disposable)
```
JSON field names (snake_case): `port`, `update_stale_after`, `command_timeout`,
`tools.<id>.{config_dir,binary,disabled}`.

- [ ] **Step 1: Write failing tests.**
  - `TestDefaultPaths_XDG`: `XDG_CONFIG_HOME=/x` → `/x/artio/config.json`.
  - `TestDefaultPaths_Fallback`: no env → `<home>/.config/artio/config.json` and
    `<home>/.cache/artio/updates.json`.
  - `TestSettingsStore_MissingReturnsDefaults`.
  - `TestSettingsStore_RoundTrip`.
  - `TestSettingsStore_InvalidJSONError`: the error message contains the path.
  - `TestUpdateCache_CorruptIsEmpty`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(store): add JSON settings store and update cache`.

---

### Task 12: Remote client (git, HTTP, npm)

**Files:** Create `internal/adapter/remote/remote.go`, `remote_test.go`

**Interfaces — Produces** (consumed by tool adapters through the `shared.Remote` interface in
Task 13):
```go
type Client struct { Runner execx.Runner; Git string /* "git" */; HTTP *http.Client; NPMRegistry string /* "https://registry.npmjs.org" */; CacheDir string /* <cache>/artio/git */; Timeout time.Duration /* 15s */ }
func (c *Client) LsRemote(ctx, repoURL, ref string) (string, error)              // `git ls-remote <url> <ref|HEAD>` → first sha
func (c *Client) FetchFile(ctx, repoURL, ref, path string) ([]byte, string, error) // dir=<CacheDir>/<sha256(url)[:16]>: git init (once), fetch --depth 1 origin <ref|HEAD>, rev-parse FETCH_HEAD, show FETCH_HEAD:<path>
func (c *Client) HTTPGet(ctx, url string) ([]byte, error)                         // 200 only; 5 MiB cap
func (c *Client) NPMLatest(ctx, pkg string) (string, error)                       // GET <registry>/<url.PathEscape(pkg) with "/" kept for scopes>/latest → .version
func GitHubURL(ownerRepo string) string                                           // "https://github.com/<ownerRepo>.git"
```
Every call applies `Timeout` through `context.WithTimeout`. Git runs with
`GIT_TERMINAL_PROMPT=0`, so it never prompts for credentials.

- [ ] **Step 1: Write failing tests.**
  - `TestLsRemote_ParsesSHA`: a fake runner returns `"abc123\tHEAD\n"`; assert the argv is
    `["ls-remote","<url>","HEAD"]` and the env contains `GIT_TERMINAL_PROMPT=0`.
  - `TestFetchFile_LocalRepo`: creates a real git repo in a temp dir with a commit containing
    `.claude-plugin/marketplace.json`, then fetches it by `file://` URL with `OSRunner`.
  - `TestNPMLatest`: an `httptest` server is checked for path `/@scope/pkg/latest` and returns
    `{"version":"1.2.3"}`.
  - `TestHTTPGet_Non200Error`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS. Commit: `feat(remote): add git, http and npm version sources`.

---

### Task 13: Tool shared kit

**Files:** Create `internal/adapter/tool/shared/{options,binary,cli,caps,skills,skilllock,claudefmt,mcpjson,updates}.go` + `_test.go`, `testdata/`

**Interfaces — Produces:**
```go
type Remote interface { // implemented by *remote.Client
	LsRemote(ctx context.Context, repoURL, ref string) (string, error)
	FetchFile(ctx context.Context, repoURL, ref, path string) ([]byte, string, error)
	HTTPGet(ctx context.Context, url string) ([]byte, error)
	NPMLatest(ctx context.Context, pkg string) (string, error)
}
type Options struct { Home, ConfigDir, Binary string; Getenv func(string) string; Runner execx.Runner; Remote Remote; Timeout time.Duration; LookPath func(string) (string, error) }

func ResolveBinary(o Options, names []string, known []string) string     // o.Binary → LookPath(names…) → first existing known path → ""
func RunCLI(ctx, o Options, bin string, args []string, stdin string) (domain.OpResult, error)
	// bin=="" → ErrBinaryNotFound; *execx.ExitError → *domain.CommandError; result Commands=[[bin args…]], Output=tail(stdout+stderr, 4 KiB)
func ToolVersion(ctx, o Options, bin string, parse func(string) string) string // `<bin> --version` with a 5s timeout, memoised per (bin); errors → ""

// Skills
func ParseSkillFile(path string) (front map[string]any, body string, err error) // YAML frontmatter between leading "---" lines (go.yaml.in/yaml/v3)
type ScanOptions struct { Origin domain.SkillOrigin; PluginID string; ReadOnly bool; SkipDot bool; SystemDir string /* e.g. ".system" → OriginSystem, ReadOnly */ }
func ScanSkills(dir string, o ScanOptions) ([]domain.Skill, error)       // a missing dir → nil,nil; entries are dirs or symlinks-to-dirs with SKILL.md; skips ".trash"; sorted by name
func DeleteSkill(root, name string) (domain.OpResult, error)            // ValidateSkillName; symlink → os.Remove (link only); dir → os.RemoveAll; the resolved path must stay under root
func SkillDetailOf(s domain.Skill) (domain.SkillDetail, error)
type SkillLock struct { Skills map[string]SkillLockEntry }              // ~/.agents/.skill-lock.json v3: source, sourceType, sourceUrl, commit, skillPath
func LoadSkillLock(home string) (SkillLock, error)                      // missing → empty
func AnnotateShared(skills []domain.Skill, lock SkillLock, agentsSkillsDir string) []domain.Skill // a symlink whose Target is under agentsSkillsDir → OriginShared + Source{Repo, URL, Commit}
func UpdateSharedSkill(ctx, o Options, name string) (domain.OpResult, error) // runs the skills installer CLI (see Step 6)
func CheckSharedSkills(ctx, o Options, skills []domain.Skill, tool domain.ToolID) []domain.UpdateStatus // LsRemote(Source.URL, HEAD) vs Source.Commit

// Claude plugin format (Claude Code + OMP)
type InstalledEntry struct { Scope, InstallPath, Version, GitCommitSha string; InstalledAt, LastUpdated time.Time }
func ParseInstalledPlugins(b []byte, path string) (map[string][]InstalledEntry, error) // requires "version": 2; else *fsx.ParseError naming path
type ManifestPlugin struct { Name, Description, Version, Category string; Source json.RawMessage }
type MarketplaceManifest struct { Name string; Plugins []ManifestPlugin }
func ParseMarketplaceManifest(b []byte) (MarketplaceManifest, error)
func ClaudeSource(raw json.RawMessage) domain.MarketplaceSource         // {"source":"github","repo"} | {"source":"git"|"url","url"} | {"source":"directory"|"local","path"}
func SourceArg(s domain.MarketplaceSource) string                       // github → "owner/repo"; git/url → url; local → path
func SplitPluginID(id string) (name, marketplace string)                // splits on the LAST "@"; no "@" → (id, "")

// MCP JSON shape shared by Claude Code + OMP
func MCPFromClaudeJSON(name string, raw map[string]any) domain.MCPServer // type missing + command → stdio; unknown keys → Extra
func MCPToClaudeJSON(s domain.MCPServer) map[string]any                 // inverse; Extra merged back; omits empty fields

// Update checks for Claude-format tools
type ClaudeFormatInput struct { Tool domain.ToolID; Marketplaces []domain.Marketplace; Plugins []domain.Plugin; LocalManifest func(mkt string) (MarketplaceManifest, string /*local sha or file hash*/, error) }
func CheckClaudeFormat(ctx, o Options, in ClaudeFormatInput) []domain.UpdateStatus
```
`CheckClaudeFormat` rules:
- **Fetch per marketplace**, using `errgroup.SetLimit(4)`:
  - github/git: `FetchFile(url, Source.Ref, ".claude-plugin/marketplace.json")`.
  - url: `HTTPGet`.
  - local: read from disk.
- **Marketplace status:** Current is the local sha (or file hash), Latest is the remote sha (or
  hash). If they differ, the state is `StateAvailable`.
- **Plugin status:** `Current = Plugin.Version` and `Latest` is the remote manifest's version for
  that plugin.
  - When both are semver (`golang.org/x/mod/semver` with a `v` prefix), the state is available iff
    Latest is greater.
  - When they are non-semver strings and differ, the state is available.
  - When the plugin has no version (`""`, `"unknown"`, `"0.0.0"`) but has a `CommitSHA` and a
    git/url `Source` in the manifest, `LsRemote` that source and compare SHAs.
  - Otherwise `StateUnknown`.
- **Errors:** a per-source failure gives `StateUnknown` with `Error`, never an aborted check.

- [ ] **Step 1: Write failing tests: binary, CLI and skills.**
  - `TestResolveBinary_Order`
  - `TestRunCLI_MapsExitError`
  - `TestRunCLI_NoBinary` → `ErrBinaryNotFound`
  - `TestScanSkills_FrontmatterAndSymlink`: fixture with `skills/a/SKILL.md`, `skills/b` → a link,
    `skills/.trash/x`; expect a, b; b has Symlink=true and Target set
  - `TestScanSkills_SystemDirReadOnly`
  - `TestDeleteSkill_SymlinkRemovesLinkOnly`: the target dir still exists
  - `TestDeleteSkill_RejectsTraversal`
  - `TestAnnotateShared` (uses the real lock-file shape from the spec)
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS. Commit: `feat(tool/shared): add binary resolution, CLI runner and skill scanning`.
- [ ] **Step 5: Write failing tests: Claude format.**
  - `TestParseInstalledPlugins_V2`
  - `TestParseInstalledPlugins_UnknownVersion` → `*fsx.ParseError`
  - `TestClaudeSource` (github, url, git, directory)
  - `TestSplitPluginID`: `"a@b"`, `"@scope/x@mkt"` → (`"@scope/x"`, `"mkt"`), `"plain"`
  - `TestMCPClaudeJSON_RoundTrip`: `alwaysLoad: true` survives via Extra; `{"type":"http","url":…,"headers":…}` → TransportHTTP
- Then implement, run, and commit: `feat(tool/shared): add claude plugin format and mcp json mapping`.
- [ ] **Step 6: Shared-skill update.**
  - First run `npx -y skills --help` once and record the update syntax in a comment.
  - If it accepts a skill name, `UpdateSharedSkill` runs `npx -y skills update <name>`. Otherwise it
    runs `npx -y skills update`, and the capability `Command` says "updates all shared skills".
  - Test `TestUpdateSharedSkill_Argv` uses the fake runner.
  - Test `TestCheckSharedSkills`: a fake Remote returns a different sha → `StateAvailable`.
  - Commit: `feat(tool/shared): add shared-installer skill update and check`.
- [ ] **Step 7: Write failing tests: `CheckClaudeFormat`** (fake Remote).
  - Semver newer → available.
  - Equal → up-to-date.
  - Version `"unknown"` + CommitSHA + url source → LsRemote compare.
  - Remote error → `StateUnknown` with Error set, and the other items are still present.
- Then implement, run, and commit: `feat(tool/shared): add claude-format update checker`.

---

### Task 14: Claude Code adapter

**Files:** Create `internal/adapter/tool/claudecode/{adapter,reader,mutator,updates}.go` + `_test.go`, `testdata/home/` (`.claude.json`, `.claude/settings.json`, `.claude/plugins/{known_marketplaces,installed_plugins}.json`, `.claude/plugins/marketplaces/m1/.claude-plugin/marketplace.json`, `.claude/skills/{s1,s2→../../.agents/skills/s2}`, `.agents/.skill-lock.json`, `.agents/skills/s2/SKILL.md`, one plugin installPath with `skills/ps/SKILL.md`)

**Interfaces:**
- Consumes: `shared.*` (Task 13), the `port` interfaces (Task 4).
- Produces: `func New(o shared.Options) *Adapter`, which implements `port.ToolAdapter`. Paths:
  - ConfigDir = `o.ConfigDir`, else `$CLAUDE_CONFIG_DIR`, else `<Home>/.claude`.
  - Claude JSON = `<ConfigDir>/.claude.json` when `CLAUDE_CONFIG_DIR` is set, else
    `<Home>/.claude.json`.
  - Binary = `ResolveBinary(o, ["claude"], [<Home>/.local/bin/claude, <Home>/.claude/local/claude])`.
  - Version parses `"2.1.348 (Claude Code)"` to `"2.1.348"`.

Reads:
- **Marketplaces:** `known_marketplaces.json`, plus names that appear only in
  `settings.json#extraKnownMarketplaces` (those get `Location: ""`).
- **Plugins:** user-scope entries in `installed_plugins.json`. `Enabled` comes from
  `settings.json#enabledPlugins`; an absent key gives `nil`.
- **Catalog:** each marketplace's `<installLocation>/.claude-plugin/marketplace.json`, with
  `Installed` marked.
- **Skills:** `ScanSkills(<ConfigDir>/skills)`, then `AnnotateShared`, plus each plugin's
  `<installPath>/skills` (OriginPlugin, ReadOnly). `Enabled` is false when
  `settings.json#skillOverrides[name] == "off"`.
- **MCP:** `.claude.json#mcpServers`.

Mutations (exact argv, all CLI except skill delete):

| Op | argv after `claude` | Via |
|---|---|---|
| marketplace add | `plugin marketplace add <SourceArg> --scope user` (+ `--sparse` none) | cli |
| marketplace remove | `plugin marketplace remove <name> --scope user` | cli |
| marketplace update | `plugin marketplace update <name>` | cli |
| plugin install / uninstall | `plugin install <id> --scope user` / `plugin uninstall <id> --scope user` | cli |
| plugin enable / disable / update | `plugin enable <id> --scope user` / `plugin disable …` / `plugin update <id> --scope user` | cli |
| mcp add | `mcp add-json <name> - --scope user` with stdin = JSON of `MCPToClaudeJSON` | cli |
| mcp edit | `mcp remove <name> --scope user` then add-json; if add fails, re-add the original JSON, and return the add error | cli |
| mcp remove | `mcp remove <name> --scope user` | cli |
| mcp enable/disable | unsupported | — |
| skill delete | `DeleteSkill(<ConfigDir>/skills, name)`; plugin skills ReadOnly | file |
| skill update | shared → `UpdateSharedSkill`; plugin → `ErrReadOnly` ("update plugin <id>"); user → `ErrNotSupported` | cli |

**Updates:** `CheckClaudeFormat`, where the local sha is `git -C <installLocation> rev-parse HEAD`
(through Runner), plus `CheckSharedSkills`.

- [ ] **Step 1: Write failing read tests** (copy the fixture to TempDir; `Getenv` returns `""`;
  fake runner).
  - `TestClaude_Info_Detected`: ConfigDir is under the temp home; capabilities follow the table.
  - `TestClaude_Marketplaces_IncludesDeclaredOnly`.
  - `TestClaude_Plugins_EnabledFromSettings`.
  - `TestClaude_InstalledPluginsUnknownVersion` → error mentions `installed_plugins.json`;
    `Skills().List` still works.
  - `TestClaude_Catalog_MarksInstalled`.
  - `TestClaude_Skills_OriginsAndOverrides`: s1 user, s2 shared, ps plugin (read-only); s1 is
    disabled via skillOverrides.
  - `TestClaude_MCP_List`.
- [ ] **Step 2: Run `go test ./internal/adapter/tool/claudecode/`.** Expected: FAIL.
- [ ] **Step 3: Implement `adapter.go` + `reader.go`.** Run the tests. Expected: PASS. Commit:
  `feat(claudecode): read marketplaces, plugins, skills and mcp`.
- [ ] **Step 4: Write failing mutation tests.**
  - `TestClaude_MutationArgv`: table-driven over every row above, asserting the fake runner's
    argv.
  - `TestClaude_MCPAdd_SecretsOnStdinNotArgv`: env `TOKEN=s3cret`; no argv element contains
    `s3cret`, stdin does, and `OpResult.Commands` doesn't.
  - `TestClaude_MCPEdit_RollbackOnAddFailure`: the second call fails, so a third call re-adds the
    original JSON with unmasked secrets.
  - `TestClaude_SkillDelete_SharedRemovesLinkOnly`.
- [ ] **Step 5: Implement `mutator.go`.** Run. Expected: PASS. Commit:
  `feat(claudecode): change state via claude CLI`.
- [ ] **Step 6: Write the failing test `TestClaude_UpdatesCheck`** (fake Remote and runner).
  Implement `updates.go`, run, and commit: `feat(claudecode): check marketplace, plugin and skill updates`.

---

### Task 15: OMP adapter

**Files:** Create `internal/adapter/tool/omp/{adapter,reader,mutator,updates}.go` + `_test.go`,
`testdata/home/.omp/...`. Fixture shapes are copied from the spec's recon: `marketplaces.json` v1,
`plugins/installed_plugins.json` v2, `plugins/package.json`, `plugins/omp-plugins.lock.json`,
`agent/mcp.json` + `agent/mcp.json.lock`, `agent/skills/`.

**Interfaces — Produces:** `func New(o shared.Options) *Adapter`.
- ConfigDir = override, else `<Home>/.omp`.
- Binary = `ResolveBinary(o, ["omp"], [<Home>/.local/bin/omp, <Home>/.bun/bin/omp])`.
- Version parses `"omp v19.7.0"` to `"19.7.0"`.

Reads:
- **Marketplaces:** from `marketplaces.json`; Location is `catalogPath`'s dir.
- **Plugins:** marketplace plugins (`installed_plugins.json`) plus npm plugins
  (`package.json#dependencies`; ID = the dependency name, `Source` = the spec). `Enabled` comes
  from `omp-plugins.lock.json#plugins[<bare name>].enabled`.
- **Catalog:** the `catalogPath` manifests.
- **Skills:** `agent/skills` plus plugin skills.
- **MCP:** `agent/mcp.json#mcpServers`.

Mutations:
- **Marketplace:** `omp plugin marketplace add <SourceArg>` | `remove <name>` | `update <name>` (cli).
- **Plugin:** `omp plugin install <id>` | `uninstall <id>` | `enable <bare>` | `disable <bare>` |
  `upgrade <bare>` (cli). Verify each target form against `omp plugin <action> --dry-run --json`
  once, and fix the table in code if it differs.
- **MCP add, edit and remove:** a file edit of `agent/mcp.json` via
  `fsx.EditFile(LockPath: agent/mcp.json.lock, CreateIfMissing: {"mcpServers":{}}\n)` +
  `jsonedit` at `Pointer("mcpServers", name)`. Enable/disable is unsupported.
- **Skills:** same as Claude (file delete; shared update).

- [ ] **Step 1: Write failing read tests.**
  - `TestOMP_Plugins_MarketplaceAndNPM`: superpowers is npm, gopls-lsp is marketplace, and both are
    enabled from the lock.
  - `TestOMP_Marketplaces`.
  - `TestOMP_MCP_List`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement the reader.** **Step 4: Run.** Expected: PASS. Commit: `feat(omp): read marketplaces, plugins, skills and mcp`.
- [ ] **Step 5: Write failing mutation tests.**
  - `TestOMP_MutationArgv` (table).
  - `TestOMP_MCPAdd_GoldenPreservesFile`: compared against `testdata/mcp_add.golden`; the `$schema`
    key and order are untouched; a `.artio.bak` exists.
  - `TestOMP_MCPAdd_CreatesFileWhenMissing`.
  - `TestOMP_MCPAdd_NameWithSlash`: the name `a/b` is stored under the key `"a/b"`.
  - `TestOMP_MCPEdit_KeepsExtraKeys`: `alwaysLoad` survives.
  - `TestOMP_MCPRemove`.
- [ ] **Step 6: Implement the mutator.** Run. Expected: PASS. Commit:
  `feat(omp): change plugins via omp CLI and mcp via file edits`.
- [ ] **Step 7: `TestOMP_UpdatesCheck`:** implement with `CheckClaudeFormat` (the local hash is the
  sha256 of the catalog file), run, and commit: `feat(omp): check updates`.

---

### Task 16: Codex adapter

**Files:** Create `internal/adapter/tool/codex/{adapter,reader,mutator,updates}.go` + `_test.go`,
`testdata/home/.codex/` (`config.toml` with marketplaces, plugins, `mcp_servers` + `.env`
subtable, and a comment; `plugins/cache/openai-bundled/browser/26.1212.41730/skills/b1/SKILL.md`;
a local marketplace dir with `.agents/plugins/marketplace.json`; `skills/.system/sys1/SKILL.md`;
`skills/u1/SKILL.md`)

**Interfaces — Produces:** `func New(o shared.Options) *Adapter`.
- ConfigDir = override, else `$CODEX_HOME`, else `<Home>/.codex`.
- Binary = `ResolveBinary(o, ["codex"], ["/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"])`.
- Version parses `"codex-cli 0.178.0-alpha.5"` to `"0.178.0-alpha.5"`.

Reads:
- **Marketplaces:** `[marketplaces.<name>]` `source_type`, `source`, `ref`. Location is `source`
  when local.
- **Plugins:** `[plugins."<id>"] enabled`. Version is the single subdirectory of
  `plugins/cache/<mkt>/<name>/`; if there are several, take the newest mtime.
- **Catalog:** for local marketplaces, read `<source>/.agents/plugins/marketplace.json` (entries
  carry no version). For git marketplaces, run `codex plugin list --available --json -m <name>`
  through the runner. This is the one documented read-via-CLI exception, because the snapshot
  location isn't in the config; parse its JSON into CatalogEntry.
- **Skills:** `ScanSkills(skills, SystemDir ".system")` plus cache plugin skills.
- **MCP:** from `[mcp_servers.<name>]`.
  - `command` and `args` give stdio; `url` gives http.
  - `env` table → Env; `http_headers` → Headers; `enabled` → Enabled.
  - Everything else (`env_vars`, `startup_timeout_sec`, `bearer_token_env_var`, …) goes to Extra.

Mutations:
- **Marketplace:** `codex plugin marketplace add <SourceArg> [--ref <ref>]` | `remove <name>` |
  `upgrade <name>` (cli).
- **Plugin install:** `codex plugin add <id>`. **Uninstall:** `codex plugin remove <id>` (cli).
- **Plugin enable/disable:** `tomledit.SetKey([]string{"plugins", id}, "enabled", bool)` (file).
- **Plugin update:** `codex plugin marketplace upgrade <mkt>`, then `codex plugin add <id>`. The
  OpResult carries both commands.
- **MCP add/edit:** `tomledit.ReplaceTable([]string{"mcp_servers", name}, …)` (file; the Codex CLI
  can't express headers or extra keys). **Remove:** `codex mcp remove <name>` (cli).
  **Enable/disable:** `SetKey(…, "enabled", bool)` (file).
- **Skills:** delete (file, `.system` read-only); update via shared.

**Updates:**
- Git marketplaces: `LsRemote` gives Latest. Current isn't recorded, so the state is
  `StateUnknown` with Latest filled in, unless a snapshot sha is found in the config.
- Plugins: `StateUnknown`.
- Shared skills: as before.

- [ ] **Step 1: Write failing read tests.**
  - `TestCodex_Plugins_VersionFromCache`.
  - `TestCodex_MCP_EnvSubtableAndExtra`: `startup_timeout_sec` lands in Extra.
  - `TestCodex_Skills_SystemReadOnly`.
  - `TestCodex_Catalog_LocalMarketplace`.
  - `TestCodex_Catalog_GitViaCLI`: the fake runner returns JSON; assert the argv.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement the reader.** **Step 4: Run.** Expected: PASS. Commit: `feat(codex): read config.toml, plugin cache and skills`.
- [ ] **Step 5: Write failing mutation tests.**
  - `TestCodex_MutationArgv`.
  - `TestCodex_PluginDisable_Golden`: only the `enabled` line changes; the comment survives.
  - `TestCodex_MCPAdd_Golden`.
  - `TestCodex_MCPEdit_PreservesExtra`.
  - `TestCodex_PluginUpdate_TwoCommands`.
- [ ] **Step 6: Implement the mutator.** Run. Expected: PASS. Commit:
  `feat(codex): change plugins and mcp via CLI and config.toml edits`.
- [ ] **Step 7: `TestCodex_UpdatesCheck`:** implement, run, and commit: `feat(codex): check updates`.

---

### Task 17: OpenCode adapter

**Files:** Create `internal/adapter/tool/opencode/...` + `testdata/home/.config/opencode/`
(`opencode.jsonc` with a comment, a `plugin` array `["opencode-foo","@scope/bar@1.2.0"]`, `mcp`
with one local and one remote server, `plugins/local.ts`, `skills/k1/SKILL.md`,
`skill/k2/SKILL.md`)

**Interfaces — Produces:** `func New(o shared.Options) *Adapter`.
- ConfigDir = override, else `$OPENCODE_CONFIG_DIR`, else `$XDG_CONFIG_HOME/opencode`, else
  `<Home>/.config/opencode`.
- The config file is the first existing of `opencode.jsonc` and `opencode.json`. If neither
  exists, writes create `opencode.json` with `{"$schema":"https://opencode.ai/config.json"}`.
- `Marketplaces()` returns nil.

Reads:
- **Plugins:** the `plugin` array. ID is the spec; Version is the pin after the last `@` that isn't
  at index 0. Local files in `plugins/` and `plugin/` are read-only entries whose ID is the
  filename.
- **Skills:** `skills/` and `skill/` (dedupe by name, `skills/` wins).
- **MCP** (`mcp.<name>`):
  - local: `command` array → Command + Args; `environment` → Env.
  - remote: `url`, `headers`.
  - `enabled` → Enabled.

Mutations (all file, via `fsx.EditFile` + `jsonedit`):
- **Plugin install:** append to `/plugin`. **Uninstall:** remove that element.
- **Plugin update:** `NPMLatest(name)`, then replace the element with `name@latest`. An unpinned
  spec gives `ErrNotSupported` ("unpinned plugins update when OpenCode starts").
- **Plugin enable/disable:** unsupported.
- **MCP add, edit, remove, enable and disable:** at `/mcp/<name>`.
- **Skills:** delete (file); update shared.

**Updates:** pinned npm plugins: `NPMLatest` vs the pin. Shared skills as before.

- [ ] **Step 1: Write failing tests.**
  - `TestOpenCode_ReadsJSONC`.
  - `TestOpenCode_MCPLocalCommandSplit`.
  - `TestOpenCode_PluginInstall_Golden`: the comment survives.
  - `TestOpenCode_PluginUpdate_Pinned` (fake Remote → `1.3.0`).
  - `TestOpenCode_PluginUpdate_UnpinnedNotSupported`.
  - `TestOpenCode_MCPAdd_CreatesConfig`: no config file → `opencode.json` created with `$schema`
    and `mcp`.
  - `TestOpenCode_MCPDisable_SetsEnabledFalse`.
  - `TestOpenCode_NoMarketplaces`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit**, in two micro commits: `feat(opencode): read config, plugins, skills and mcp`
  and `feat(opencode): edit plugins and mcp in opencode.json`.

---

### Task 18: Pi adapter

**Files:** Create `internal/adapter/tool/pi/...` + `testdata/home/.pi/agent/` (`settings.json` with
`packages: ["npm:@foo/pi-tools@1.0.0", "git:github.com/u/r", {"source":"npm:bar"}]`, plus
`skills/p1/SKILL.md`)

**Interfaces — Produces:** `func New(o shared.Options) *Adapter`.
- ConfigDir = override, else `$PI_CODING_AGENT_DIR`, else `<Home>/.pi/agent`.
- Binary is `pi`.
- `Marketplaces()` and `MCP()` return nil.

Reads:
- **Plugins:** `settings.json#packages`. Strings and `{source}` objects both count. ID and Source
  are the source string; Version is the npm pin if present.
- **Skills:** `skills/`.

Mutations: `pi install <source>` | `pi remove <source>` | `pi update <source>` (cli).
Enable/disable is unsupported. Before coding, verify the subcommand names against the Pi README
(`docs/packages.md` in pi-mono) and record the URL in a comment.

**Updates:** npm sources: `NPMLatest` vs the pin (unpinned → `StateUnknown`). Shared skills.

- [ ] **Step 1: Write failing tests.**
  - `TestPi_PackagesStringAndObject`.
  - `TestPi_MutationArgv`.
  - `TestPi_NoMCPNoMarketplaces`: `Info().Capabilities.Supports(KindMCP, ActList) == false`.
  - `TestPi_UpdatesCheck`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
  Commit: `feat(pi): add pi adapter for packages and skills`.

---

### Task 19: API contract and DTOs

**Files:**
- Create: `api/openapi.yaml`, `api/oapi-codegen.models.yaml`, `api/oapi-codegen.server.yaml`
- Create: `internal/adapter/apidto/{types.gen.go,mapping.go,mapping_test.go}`
- Modify: `Makefile` (`gen` target), `go.mod` (pin the generator with
  `go get -tool github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen`; `make gen` runs
  `go tool oapi-codegen`)

**Interfaces — Produces:**
- OpenAPI 3.1 schemas with camelCase JSON:
  - `Tool`, `Capability`, `Marketplace`, `MarketplaceSource`, `Plugin`, `CatalogEntry`
  - `Skill`, `SkillDetail`, `McpServer`, `OpResult`, `UpdateStatus`
  - `UpdateReport` (+ `stale: boolean`), `Settings` (+ read-only `path`), `Problem` (RFC 9457:
    type, title, status, detail)
  - `CheckUpdatesRequest{tools?: ToolId[]}` (body of `POST /updates/check`, optional)
  - `reveal` boolean query param on the MCP `GET` list and item
  - `InstallPluginRequest{id}`, `AddMarketplaceRequest{source}`
- `Capability` is serialized as a list:
  `capabilities: [{kind, action, supported, via, command}]`.
- Paths are exactly the spec's HTTP API list, under `/api/v1`. Mutations return `OpResult`.
- `mapping.go`: `ToolToDTO(domain.Tool) apidto.Tool` and similar for every type, plus the inverse
  for `McpServer`, `MarketplaceSource` and `Settings`.

- [ ] **Step 1: Write `openapi.yaml`.** Run `make gen`. Expected: `types.gen.go` and
  `internal/adapter/httpapi/server.gen.go` are generated with no errors.
- [ ] **Step 2: Write failing tests.**
  - `TestMapping_MCPRoundTrip`.
  - `TestMapping_CapabilitiesFlattenSorted`: sorted by kind then action.
  - `TestMapping_SettingsDurationsAsStrings`.
- [ ] **Step 3: Implement `mapping.go`.** Run `go test ./internal/adapter/apidto/`. Expected: PASS.
- [ ] **Step 4: Commit:** `feat(api): add OpenAPI contract and generated DTOs`.

---

### Task 20: CLI foundation and composition root

**Files:**
- Create: `internal/adapter/cli/{root,output,errors,confirm,tools,version,config}.go` + `_test.go`
- Create: `cmd/artio/main.go`

**Interfaces — Produces:**
```go
type Deps struct { App *app.App; Out, Err io.Writer; In io.Reader; IsTTY bool }
func NewRootCmd(d Deps) *cobra.Command
// global persistent flags: --tool string, --output table|json (default table), --yes, --no-color, --home string (hidden from short help: "use DIR as home directory")
func ExitCode(err error) int // nil 0; ErrInvalidArgument 2; ErrNotFound/ErrToolNotDetected 3; ErrNotSupported/ErrReadOnly 4; ErrConflict 5; ErrCommandFailed/ErrBinaryNotFound 6; other 1
func render(d Deps, format string, v any, table func(*tabwriter.Writer)) error // json: apidto via mapping, 2-space indent
func confirm(d Deps, yes bool, prompt string) (bool, error) // --yes → true; not a TTY and not --yes → error "use --yes to confirm in non-interactive mode"
```
`cmd/artio/main.go`:
1. Pre-parse `--home` (default `os.UserHomeDir()`).
2. Build the `jsonfile` stores from `DefaultPaths`.
3. Load settings.
4. Build the five adapters with `shared.Options`: the overrides from `Settings.Tools`, `OSRunner`,
   a `remote.Client`, and `CommandTimeout`. Skip tools with `Disabled`.
5. Create the `app.New` registry.
6. Run `NewRootCmd(...).ExecuteContext(signal.NotifyContext(...))`.
7. Exit with `os.Exit(ExitCode(err))`.

Commands in this task:
- `artio version` prints `buildinfo.String()`.
- `artio tools` prints a table (ID, NAME, DETECTED, CONFIG DIR, VERSION, BINARY). `-o json` prints
  the tools with their capabilities.
- `artio config path|get [key]|set <key> <value>`.

- [ ] **Step 1: Write failing tests** (they run the cobra root with `apptest` fakes and capture
  `Out`).
  - `TestToolsCmd_Table`.
  - `TestToolsCmd_JSON`: the output parses as `[]apidto.Tool`.
  - `TestExitCode_Mapping` (table).
  - `TestConfirm_NonTTYRequiresYes`.
  - `TestConfigSet_InvalidKeyExit2`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Smoke-test `go run ./cmd/artio tools`** on this machine. Expected: claude-code,
  codex and omp are detected; opencode and pi are not detected.
- [ ] **Step 6: Commit:** `feat(cli): add root command, output rendering and tools command`, then
  `feat(cmd): wire adapters into composition root`.

---

### Task 21: CLI resource commands

**Files:** Create `internal/adapter/cli/{marketplace,plugin,skill,mcp,update}.go` + `_test.go`

**Interfaces — Consumes:** `app.App` services (Task 5/6), `render`, `confirm` and `ExitCode`
(Task 20).

Commands (`--tool` is required for writes; for `list` without `--tool`, iterate over detected tools
and add a TOOL column):
- `marketplace list | add <source> [--type github|git|url|local] [--ref r] | remove <name> | update <name>`
  - The type is inferred when omitted: `owner/repo` → github, `http(s)://…` → url (a `.git` suffix
    → git), an absolute path → local.
- `plugin list [--available] | install <id> | uninstall <id> | enable <id> | disable <id> | update <id>|--all`
- `skill list | show <name> | delete <name> | update <name>|--all`
  - `show` prints the metadata table, then the body.
- `mcp list [--show-secrets] | show <name> [--show-secrets] | add <name> (--command c [--arg a]... [--env K=V]... | --url u [--header K=V]... [--transport http|sse|ws]) | edit <name> [same flags; omitted flags keep current values] | remove <name> | enable <name> | disable <name>`
- `update check [--tool id]` prints a table of items with State `available` (or `unknown` with
  `--all`).
- **Confirmation:** destructive operations (remove, uninstall, delete, update, edit) call `confirm`
  with a prompt that includes the capability `Command` (or the file path for ViaFile).
- **After success**, print `OpResult.Output` and `Restart <Tool> to apply.`

- [ ] **Step 1: Write failing tests.**
  - `TestPluginInstall_RequiresTool` → exit 2.
  - `TestPluginList_AllToolsHasToolColumn`.
  - `TestMCPAdd_ParsesFlags`: the fake receives `Args ["-y","pkg"]` and `Env{"K":"V"}`.
  - `TestMCPEdit_KeepsUnspecifiedFields`.
  - `TestMCPList_MasksByDefault`.
  - `TestSkillDelete_PromptShowsPath`.
  - `TestMarketplaceAdd_InfersType` (table).
  - `TestUpdateCheck_PrintsAvailable`.
  - `TestNotSupportedExit4`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit, one per resource:** `feat(cli): add marketplace commands`,
  `feat(cli): add plugin commands`, `feat(cli): add skill commands`, `feat(cli): add mcp commands`,
  `feat(cli): add update check command`.

---

### Task 22: HTTP API, local security and `serve`

**Files:**
- Create: `internal/adapter/httpapi/{handlers,errors,security,spa,server}.go` + `_test.go`;
  `internal/adapter/httpapi/security_dev.go` (`//go:build dev`) + `security_release.go`
  (`//go:build !dev`)
- Create: `web/embed.go` (`//go:embed all:dist` → `var Dist embed.FS`), `web/dist/index.html`
  placeholder (a "UI not built — run make web" page)
- Create: `internal/adapter/cli/serve.go` + `_test.go`

**Interfaces — Produces:**
```go
type Config struct { Port int; Token string; DistFS fs.FS; Dev bool }
func NewServer(a *app.App, cfg Config) http.Handler        // mux: /auth, /api/v1/* (strict handlers), /* SPA (index.html fallback for non-file paths)
func NewToken() (string, error)                            // 32 random bytes, base64url
// security.go middleware order: hostCheck → (for /api) cookieAuth → originCheck (non-GET/HEAD)
func problem(w http.ResponseWriter, err error)             // domain error → status: InvalidArgument 400, NotFound/ToolNotDetected 404, ReadOnly 403, Conflict 409, BinaryNotFound 424, NotSupported 501, CommandFailed 502, else 500; type "urn:artio:problem:<kebab>"
const devAllowed = true/false                              // build-tag constant; dev adds "localhost:5173" to the host and origin allowlists
```
- **Auth flow:** `GET /auth?token=T` checks T in constant time. It then sets the cookie
  `artio_session=T; Path=/; HttpOnly; SameSite=Strict` and redirects with 303 to `/`. A bad token
  gets 401.
- **Host allowlist:** `127.0.0.1:<port>` and `localhost:<port>`. Anything else gets 403.
- **Origin:** non-GET requests need `Origin` equal to `http://127.0.0.1:<port>` or
  `http://localhost:<port>`, else 403.
- **`artio serve [--port N] [--no-open] [--dev]`:**
  - Port: the flag, else settings, else 7777. If the port is busy, try the next 20 ports.
  - Binds `127.0.0.1` only.
  - Prints `artio UI: http://127.0.0.1:<p>/auth?token=<T>`, and opens it with `open` (macOS) or
    `xdg-open` (Linux) unless `--no-open`.
  - Shuts down gracefully on SIGINT with a 5s drain.
  - `--dev` without the build tag → error "dev mode requires a dev build".

- [ ] **Step 1: Write failing tests** (`httptest` with `apptest` fakes):
  - `TestAuth_SetsCookieAndRedirects`.
  - `TestAuth_BadToken401`.
  - `TestAPI_NoCookie401`.
  - `TestHost_Foreign403` (`Host: evil.com:7777`).
  - `TestOrigin_ForeignPost403`.
  - `TestOrigin_MissingPost403`.
  - `TestAPI_ListTools200`: JSON decodes to `[]apidto.Tool`.
  - `TestAPI_MCPListMasked` / `?reveal=true` unmasked.
  - `TestProblem_StatusMapping` (table over every domain error).
  - `TestAPI_UpdatesIncludesStale`.
  - `TestSPA_FallbackServesIndex` (`/tools/omp/plugins` → index.html).
  - `TestSPA_AssetNotFound404` (`/assets/x.js` missing → 404).
  - `TestServe_DevFlagRejectedInRelease`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement the strict-server handlers.** They call `app` services and map with
  `apidto`. Then implement the middleware, the SPA handler and the serve command.
- [ ] **Step 4: Run `go test -race ./...` and `go test -race -tags dev ./internal/adapter/httpapi/`.**
  Expected: PASS.
- [ ] **Step 5: Commit**, in four micro commits:
  - `feat(httpapi): add REST handlers and problem responses`
  - `feat(httpapi): add token, host and origin protection`
  - `feat(httpapi): serve embedded SPA`
  - `feat(cli): add serve command`
- [ ] **Step 6: Run the security check by hand.**
  - Start the server with `go run ./cmd/artio serve --no-open`.
  - `curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:7777/api/v1/tools` → `401`.
  - `curl -H 'Host: evil.com' …` → `403`.
  - `curl` with the cookie → `200`.

---

### Task 23: End-to-end verification

**Files:** Create `internal/e2e/e2e_test.go`, `internal/e2e/testdata/*.golden`

- [ ] **Step 1: Write `TestE2E_ToolsAndListsGolden`.**
  - Build the binary into a temp dir.
  - Assemble a home by copying each adapter's `testdata/home` into one temp dir. Set
    `PATH=<empty dir>` so no real CLI is found, and clear `XDG_*`, `CLAUDE_CONFIG_DIR`,
    `CODEX_HOME`, `OPENCODE_CONFIG_DIR` and `PI_CODING_AGENT_DIR`.
  - Run `artio --home <dir> tools -o json`, then `plugin list -o json`, `mcp list -o json` and
    `skill list -o json` for each tool.
  - Compare with golden files, regenerated with `-update`.
- [ ] **Step 2: Write `TestE2E_MCPRoundTripOMP`.**
  - `mcp add t1 --command echo --tool omp --yes`, then `edit t1 --arg hi`, then `remove t1`.
  - The final `mcp.json` is byte-identical to the fixture, except that a `.artio.bak` exists.
- [ ] **Step 3: Run `go test -race ./internal/e2e/`.** Expected: PASS. Commit:
  `test(e2e): add binary-level golden tests`.
- [ ] **Step 4: Verify on the real machine, read-only.**
  - `go run ./cmd/artio tools`, `plugin list --tool claude-code`, `mcp list --tool omp` and
    `skill list --tool claude-code`.
  - Counts match the files: 32 Claude plugins, 7 OMP MCP servers; skills include `ahrefs-python`
    as `shared`.
- [ ] **Step 5: Verify on the real machine with reversible writes.**
  - `artio mcp add artio-probe --command echo --tool omp --yes`, then `mcp remove artio-probe …`.
    `diff ~/.omp/agent/mcp.json ~/.omp/agent/mcp.json.artio.bak` shows only the probe entry.
  - Pick one Claude plugin, record its current `Enabled`, toggle it with
    `artio plugin enable|disable <id> --tool claude-code --yes`, then toggle it back.
    `settings.json#enabledPlugins` must end byte-identical to where it started.
- [ ] **Step 6: Run `make lint test build`.** Expected: all green. Report the results to the user,
  with the outputs.
