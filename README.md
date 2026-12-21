# artio

One place to manage the marketplaces, plugins, skills and MCP servers of your
local coding agents: Claude Code, Codex, OMP, OpenCode and Pi.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/plugins-dark.png">
  <img alt="The artio web UI on the Claude Code plugins tab: each plugin with a description, its version, an on/off switch and a badge when it has an update" src="docs/screenshots/plugins-light.png">
</picture>

artio is a single binary. Use it from the command line, or run `artio serve`
for a local web UI embedded in the same binary. It reads each tool's own
configuration, so what you see is what the agent sees. To make a change it uses
the tool's own CLI where the tool has a command for it, and otherwise edits the
config file safely: it keeps a `.artio.bak` backup and refuses to write if the
file changed since it was read.

macOS and Linux only.

## Install

With [Homebrew](https://brew.sh), on macOS or Linux:

```sh
brew install ibrahimsn98/tap/artio
```

Or download a release binary for macOS or Linux (amd64 or arm64) from the
[releases page](https://github.com/ibrahimsn98/artio/releases), unpack it and
put `artio` on your `PATH`. Each release has a `checksums.txt`.

On macOS, a binary downloaded with a browser is blocked at first, because it is
not signed by Apple. Allow it with:

```sh
xattr -d com.apple.quarantine artio
```

Or install with Go:

```sh
go install github.com/ibrahimsn98/artio/cmd/artio@latest
```

`go install` gives you the full CLI, but not the web UI: `artio serve` then
shows a placeholder page. For the UI, use
Homebrew, a release binary, or `make build` from a clone.

## Quick start

```sh
artio tools          # which agents are installed, and what artio can do with each
artio plugin list    # plugins across all detected tools
artio serve          # open the web UI
```

Commands that change something take the tool to change:

```sh
artio marketplace add owner/repo --tool claude-code
```

The source can also be a git URL, the URL of a `marketplace.json` or a local
folder (`./my-plugins`).

`artio --help` lists the other commands (marketplaces, skills, MCP servers,
update checks, config). Add `-o json` for machine-readable output.

## More screenshots

The overview: what needs your attention, and what each agent has installed.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png">
  <img alt="The artio overview: the available updates with an Update all button, and one card per coding agent" src="docs/screenshots/overview-light.png">
</picture>

Editing an MCP server. Secrets stay masked, and a value you leave untouched is
kept.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/mcp-form-dark.png">
  <img alt="The MCP server edit form, with its environment values masked" src="docs/screenshots/mcp-form-light.png">
</picture>

Updates across every tool, one by one or all at once. Before it updates
anything, artio shows the exact commands and asks.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/updates-dark.png">
  <img alt="The updates page, listing available marketplace, plugin and skill updates" src="docs/screenshots/updates-light.png">
</picture>

## Supported tools

| Tool | Marketplaces | Plugins | Plugin enable/disable | Skills | MCP servers | MCP enable/disable |
|---|---|---|---|---|---|---|
| Claude Code | yes | yes | yes | yes | yes | no |
| Codex | yes | yes | yes | yes | yes | yes |
| OMP | yes | yes | yes | yes | yes | no |
| OpenCode | no | yes | no | yes | yes | yes |
| Pi | no | yes | no | yes | yes | yes |

Marketplaces, plugin enable/disable and MCP enable/disable depend on what the
tool itself offers. artio shows only what a tool supports. The table is generated
from `artio tools -o json` (see `internal/e2e/testdata/tools.golden`).

For Claude Code, the skills page also shows when each skill was last used, so you
can find the ones you no longer need. That comes from a record Claude Code keeps
itself: artio never reads your conversations to work it out.

Codex also installs plugins from your ChatGPT account, which its `config.toml`
does not list. artio lists them from Codex's plugin cache and can only
uninstall them: Codex installs them from the account, not from a marketplace.

When a marketplace's repository moves, Claude Code and OMP can follow it with
its plugins still installed: use "Change source" in the marketplace's menu, or
`artio marketplace set-source <name> <new source> --tool <tool>`. Nothing
changes unless the marketplace at the new source has the same name. Claude Code
turns auto-update off for a marketplace that moved; artio tells you when it does.

Claude Code can also add a marketplace at a branch, tag or commit, or move it
from one to another: fill in "Branch, tag or commit", or pass `--ref`. Without
one, it follows the default branch.

## Security model

`artio serve` is meant for you alone, on your machine.

- It listens on `127.0.0.1` only.
- Each launch creates a single-use login token, printed and opened as
  `/auth?token=...`. It is exchanged for a separate random session cookie
  (HttpOnly, SameSite=Strict, per port).
- A Host header allowlist blocks DNS rebinding, and requests that change
  state must carry a matching Origin.
- Request bodies are JSON only, capped at 1 MiB, and the UI is served with a
  strict Content Security Policy (`script-src 'self'`).
- MCP secrets (environment variables, headers, and tool-declared secret fields)
  are masked unless you explicitly reveal them.
- Settings can point a tool at a different binary, which artio then runs.
  That is a code-execution path, guarded by the session and Origin checks.

See [SECURITY.md](SECURITY.md) for the full threat model and how to report a
vulnerability.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), including how to add support for
another tool. Please follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

GPL-3.0. See [LICENSE](LICENSE).
