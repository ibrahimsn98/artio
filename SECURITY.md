# Security policy

## Reporting a vulnerability

Please do not open a public issue for a security problem. Report it privately
through GitHub: open the repository's **Security** tab, choose **Report a
vulnerability**, and describe the issue (GitHub private vulnerability
reporting, also called Security Advisories). Include the artio version
(`artio version`), your OS, and steps to reproduce.

You can expect an acknowledgement, and a fix or a mitigation plan, as soon as
a maintainer is able to look at it. Only the latest release is supported.

## Threat model

artio is a local tool. It runs as you, on your machine, and edits the
configuration files of your coding agents. The web UI (`artio serve`) is
designed so that nothing but you, in a browser on the same machine, can use it.

- **Loopback only.** The server binds `127.0.0.1`. It is never reachable from
  the network.
- **Single-use login token.** Each launch creates a random token, printed and
  opened as `/auth?token=...`. It is exchanged once for a separate random
  session cookie (HttpOnly, SameSite=Strict, named per port). The token cannot
  be reused.
- **DNS rebinding.** The `Host` header must match an allowlist of loopback
  names and the server's port.
- **CSRF.** Requests that change state (anything but GET) must carry a matching
  `Origin`. Request bodies must be JSON and are capped at 1 MiB.
- **Content Security Policy.** The UI is served with a strict CSP
  (`script-src 'self'`).
- **Secrets.** MCP server secrets (environment variables, headers, and fields
  a tool declares as secret) are masked in API responses unless you explicitly
  ask to reveal them.

### Known sensitive capabilities

- `PUT /settings` can point a tool at a different binary, which artio then
  runs. That is a code-execution path by design (you can already run any
  binary from your own shell). It is protected by the session cookie and the
  Origin check, so any bypass of those is a vulnerability worth reporting.
- Installing a plugin, marketplace or MCP server runs the tool's own CLI or
  writes its config. Those sources run code with your privileges once the
  agent uses them. Review what you install.

### Out of scope

- Attacks that need local code execution as your user, or read access to your
  session cookie or home directory.
- Running `artio serve` behind a proxy or tunnel that exposes it to others.
  This is unsupported.
