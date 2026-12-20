# Contributing to artio

Thanks for helping. By taking part you agree to follow the
[Code of Conduct](CODE_OF_CONDUCT.md). Report security problems privately, as
described in [SECURITY.md](SECURITY.md).

## Requirements

- Go 1.27
- Node 22 and [pnpm](https://pnpm.io) for the web UI
- macOS or Linux (Windows is not supported)

## Layout

- `cmd/artio`: the entry point; wires the adapters together.
- `internal/domain`: tools, capabilities and resource types.
- `internal/app`: use cases and the ports (interfaces) the adapters implement.
- `internal/adapter/tool/<tool>`: one adapter per coding agent.
- `internal/adapter/cli`, `internal/adapter/httpapi`: the CLI and the HTTP API.
- `api/openapi.yaml`: the API contract. Go server code and the web client's
  types are generated from it (`make gen`).
- `packaging/homebrew`: generates the Homebrew formula for a release.
- `web`: the React UI. Its build output, `web/dist`, is embedded in the binary.

## Make targets

| Target | What it does |
|--------|--------------|
| `make test` | `go test -race ./...` |
| `make lint` | `golangci-lint run` |
| `make build` | Builds the web UI, then `bin/artio` |
| `make gen` | Regenerates Go and TypeScript code from `api/openapi.yaml` |
| `make web` | Builds the web UI into `web/dist` |
| `make web-test`, `make web-lint` | Vitest and Biome for the UI |
| `make demo-home DIR=<abs dir>` | Assembles a home with sample data to serve a demo from |

CI runs the same checks, and fails if `make gen` leaves a diff.

## Working on the web UI

Dev mode exists only in builds with the Go `dev` build tag, and needs the
`--dev` flag, which makes the server trust the Vite origin. Run two processes:

```sh
go run -tags dev ./cmd/artio serve --dev --no-open   # API on 127.0.0.1:7777
pnpm --dir web dev                                    # Vite on localhost:5173
```

Vite proxies `/api` and `/auth` to the Go server. With `--dev`, `artio serve` prints a
second single-use login link for `localhost:5173`; open that one. The session
cookie is named `artio_session_<port>`.

Without a UI build, `artio serve` shows a "run make web" placeholder page. That
is also what `go install` users get.

### A demo home that touches nothing real

To try the UI, or take screenshots, without reading your own agents'
configuration, build a demo home from the sample data in
`internal/e2e/testdata/demo`:

```sh
make demo-home DIR=/abs/path/demo
make build
PATH=/abs/path/demo/fakebin bin/artio --home /abs/path/demo/home serve --no-open
```

`PATH` holds only a fake `codex`, so no real tool binary runs.

Don't check for updates there: the marketplaces are made up and `git` is not on
that `PATH`, so most checks fail and replace the sample updates. A new demo home
brings them back.

## Commits and pull requests

Use [Conventional Commits](https://www.conventionalcommits.org/):
`feat(scope): ...`, `fix(scope): ...`, `docs: ...`, `test: ...`, `refactor: ...`,
`build: ...`. The release changelog is grouped by these types. Keep commits
small and focused, and include tests with behavior changes. Never run a test
against your real home directory; tests use temp dirs and fixtures.

## Releasing

1. Optional: describe the release in `docs/releases/<tag>.md`. Without that
   file the notes list the commits since the last release.
2. Make sure CI is green on `main`, then push a version tag:
   `git tag v1.2.3 && git push origin v1.2.3`.
3. The release workflow builds the binaries and creates a **draft** release.
   Check it on GitHub, then publish it.
4. Publishing starts the homebrew workflow, which updates the formula in
   [ibrahimsn98/homebrew-tap](https://github.com/ibrahimsn98/homebrew-tap).
   Pre-releases (`v1.2.3-rc.1`) are left out. Change the formula in
   `packaging/homebrew`, not in the tap.

## Adding a tool adapter

The Pi adapter, `internal/adapter/tool/pi/`, is the smallest complete example.
Read it alongside this list.

1. **Register the tool in the domain.** In `internal/domain/tool.go` add a
   `ToolID` constant, add it to `AllToolIDs()` and give it a `DisplayName()`.
   Add the id to the `ToolID` enum in `api/openapi.yaml` and run `make gen`.

2. **Implement the ports.** Your adapter implements `port.ToolAdapter`
   (`internal/app/port`): `ID`, `Info`, and the `Marketplaces`, `Plugins`,
   `Skills`, `MCP` and `Updates` ports. Return `nil` from `Marketplaces()` or
   `MCP()` when the tool has no such resource, as Pi does for marketplaces.
   `adapter.go` holds the constructor (`New(shared.Options)`), config
   directory resolution, binary lookup and version parsing.

3. **Declare capabilities.** In `adapter.go`, `capabilities()` returns a table
   of resource kind, action and how it is done: `shared.CLI("pi install
   <source>")` for a call to the tool's own CLI (the string is documentation of
   the argv), `shared.File(path)` for a direct file edit, or `listed` for a
   read from files. Leave out actions the tool cannot do; they are reported as unsupported. Use the helpers in `internal/adapter/tool/shared` (`SkillCaps`,
   `ResolveBinary`, `RunCLI`, `CheckArg`) rather than reimplementing them.

4. **Write the reader.** `reader.go` parses the tool's files into domain types
   (plugins, skills, MCP servers). Be tolerant of missing files and unknown
   fields; report invalid JSON as a `*fsx.ParseError` that names the file.
   Mask secrets through the shared helpers.

5. **Write the mutator.** `mutator.go` changes things. Prefer the tool's CLI
   for packages and marketplaces, and edit config files directly (with
   `internal/platform/jsonedit`) only
   where the CLI has no equivalent. Never put secrets in argv. Pass every user
   value through `shared.CheckArg` so it cannot be read as an option.

6. **Write the update check.** `updates.go` implements `Check` for update
   status, using the shared `Remote` client.

7. **Add fixtures and tests.**
   - `testdata/home/` is a fake home directory with the tool's config files,
     skills and MCP servers. Tests copy it to a temp dir; never point a test at
     a real home.
   - Tests use a fake runner for CLI calls and assert the exact argv.
   - File edits are checked against `testdata/*.golden` (`mcp_add.golden`,
     `mcp_edit.golden`, ...), so formatting regressions show up in review.
   - Cover tolerant parsing, capabilities, config-dir resolution and the
     detected/undetected cases.

8. **Wire it in.** Add a constructor to the `constructors` map in
   `newToolSet` (`cmd/artio/main.go`).

9. **Extend the e2e test.** Add your tool to `toolTrees` and `tools` in
   `internal/e2e/e2e_test.go` so its `testdata/home` is merged into the shared
   fixture home, then refresh the goldens with
   `go test ./internal/e2e -update` and review the diff. Give the tool sample
   data in `testdata/demo` too, and add it to the README matrix.

Run `make test lint` before opening the pull request.
