# artio Web UI and Release Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the React web UI that `artio serve` embeds. It offers full parity with the CLI over
`/api/v1`. Then ship release builds and open-source docs.

**Architecture:**
- A Vite SPA in `web/`. The build output in `web/dist` is embedded by `web/embed.go`, which already
  exists from the core plan's Task 22.
- Types for the API client are generated from `api/openapi.yaml`.
- Server state lives only in TanStack Query. URL state (tab, filters, sort) lives in TanStack
  Router's typed search params.
- Feature folders, one per resource, share a single `DataTable` and a single `ConfirmActionDialog`.

**Tech Stack:**
- React 19, TypeScript (strict), Vite, pnpm
- Tailwind v4, shadcn/ui (neutral, CSS variables)
- TanStack Router (file-based), Query, Table
- openapi-typescript + openapi-fetch, react-hook-form + zod, react-markdown + remark-gfm
- Biome, Vitest + Testing Library + MSW, GoReleaser

**Spec:** `docs/superpowers/specs/2026-12-16-artio-design.md` (sections "Web UI", "Local security",
"Quality and project hygiene").

**Depends on:** `docs/superpowers/plans/2026-12-16-artio-core.md`, Tasks 1–23, complete. The API and
`serve` must exist.

## Global Constraints

- Everything in the core plan's Global Constraints applies: commit identity, Conventional Commits,
  no AI trailers, macOS and Linux only.
- **shadcn default tokens only.** Base color `neutral`, CSS variables, light and dark. Do not edit
  the generated token values in `src/index.css`. Custom styling uses existing tokens (`bg-muted`,
  `text-muted-foreground`, …), never raw hex colors.
- **Theme:** `light | dark | system`, stored in `localStorage["artio-theme"]`; default `system`.
- **Allowed runtime deps:**
  - react, react-dom
  - @tanstack/react-router, @tanstack/react-query, @tanstack/react-table
  - openapi-fetch, zod, react-hook-form, @hookform/resolvers
  - react-markdown, remark-gfm, sonner
  - lucide-react, class-variance-authority, clsx, tailwind-merge
  - the radix packages shadcn pulls in
- **Allowed dev deps:**
  - vite, @vitejs/plugin-react, @tanstack/router-plugin, tailwindcss, @tailwindcss/vite
  - typescript, @biomejs/biome, vitest, @testing-library/react, @testing-library/user-event,
    jsdom, msw, openapi-typescript
- **Copy (exact strings):**
  - unsupported tab: `"<Tool> doesn't support <marketplaces|MCP servers>."`
  - undetected tool: `"<Tool> not found at <configDir>."`
  - restart hint toast: `"Restart <Tool> to apply."`
  - session expired: `"Session expired. Re-open the link printed by artio serve."`
- **API base:** relative `/api/v1`. Every request uses `credentials: "same-origin"`. A 401 response
  anywhere shows the session-expired screen.
- **Route paths:** `/`, `/tools/$toolId/$tab` (tab ∈ `marketplaces | plugins | skills | mcp`),
  `/updates`, `/settings`.
- **Query keys:** `["tools"]`, `["tool", toolId, kind]` (kind ∈ `marketplaces | plugins | catalog | skills | mcp`),
  `["skill", toolId, name]`, `["updates"]`, `["settings"]`.

## Review Focus

1. **An undetected tool or an unsupported resource.** Its route renders the exact copy above and
   never requests the API. Test: Task 4 (`renders unsupported state without fetching`).
2. **Masked secrets in the MCP edit form.** Untouched secret fields are submitted as `••••••`, so
   the server keeps the value. A user who clears a field sends an empty value. Test: Task 6
   (`keeps masked secrets on submit`).
3. **A long-running mutation (up to 2 min).** The confirm dialog shows a pending state and blocks
   double submits. A 502 shows the command's stderr detail from `Problem.detail`. Test: Task 5
   (`shows problem detail on failure and prevents double submit`).
4. **The session token is lost or the server restarted.** A 401 shows the session-expired screen
   instead of an empty table. Test: Task 2 (`401 shows session expired`).
5. **Deep links with stale filters** (e.g. `?mkt=removed`). Unknown filter values are dropped by the
   zod search validator, not crashing the page. Test: Task 3 (`ignores invalid search params`).

---

## File Structure

```
web/package.json, pnpm-lock.yaml, vite.config.ts, tsconfig.json, tsconfig.app.json, biome.json, components.json, index.html
web/src/main.tsx                       QueryClient + RouterProvider + ThemeProvider + Toaster
web/src/index.css                      tailwind + shadcn tokens (generated, unmodified)
web/src/routes/__root.tsx              shell: SidebarProvider, AppSidebar, <Outlet/>, SessionGate
web/src/routes/index.tsx               overview
web/src/routes/tools.$toolId.$tab.tsx  tool page (tabs → feature tables)
web/src/routes/updates.tsx, settings.tsx
web/src/api/schema.d.ts                generated (openapi-typescript)
web/src/api/client.ts                  openapi-fetch client + ApiError + 401 event
web/src/api/queries.ts                 queryOptions factories per key
web/src/api/mutations.ts               useOpMutation (invalidate + toast + restart hint)
web/src/lib/capabilities.ts            supports(), commandFor(), kindLabel()
web/src/components/ui/*                shadcn generated
web/src/components/{app-sidebar,theme-provider,mode-toggle,data-table,confirm-action-dialog,unsupported-state,error-state,session-gate}.tsx
web/src/features/{marketplaces,plugins,skills,mcp,updates,settings}/*
web/src/test/{setup.ts,server.ts,fixtures.ts}
.goreleaser.yaml, .github/workflows/release.yml
CONTRIBUTING.md, CODE_OF_CONDUCT.md, SECURITY.md, .github/ISSUE_TEMPLATE/{bug,feature}.yml, .github/pull_request_template.md
docs/screenshots/*.png
```

---

### Task 1: Web scaffold, tooling and build integration

**Files:**
- Create: everything under `web/` listed in File Structure except `routes/*` content and
  `features/*`
- Modify: `Makefile` (`web`, `web-test`, `web-lint` targets; `build` depends on `web`),
  `.github/workflows/ci.yml` (pnpm setup + `make web-lint web-test`), `.gitignore`

**Interfaces — Produces:**
- pnpm scripts:
  - `dev`, `build` (`tsc -b && vite build`), `test` (`vitest run`)
  - `lint` (`biome check .`), `gen:api` (`openapi-typescript ../api/openapi.yaml -o src/api/schema.d.ts`)
- Vite dev proxy: `/api` and `/auth` → `http://127.0.0.1:7777` with `changeOrigin: false`, so the
  Host stays `localhost:5173`, which the dev build allows.
- `make gen` also runs `pnpm --dir web gen:api`.

- [ ] **Step 1: Scaffold.**
  - `pnpm create vite web --template react-ts`.
  - Add Tailwind v4 (`@tailwindcss/vite`).
  - `pnpm dlx shadcn@latest init` with base color neutral and CSS variables yes.
  - Add the shadcn components: `button badge table input dropdown-menu dialog alert-dialog sheet tabs select switch checkbox tooltip sonner sidebar skeleton separator form label textarea card`.
  - Add `@tanstack/router-plugin` with file-based routes in `src/routes`.
- [ ] **Step 2: Configure Biome** (format plus recommended lint; ignore `src/components/ui` and
  `schema.d.ts`), **Vitest** (jsdom, `src/test/setup.ts` starting the MSW server) and **strict
  TS** (`noUncheckedIndexedAccess: true`).
- [ ] **Step 3: Write the smoke test `src/test/smoke.test.tsx`.** Render `<App/>` with an MSW
  `GET /api/v1/tools` returning `[]`, and assert the heading "artio" is visible. Run
  `pnpm --dir web test`. Expected: PASS.
- [ ] **Step 4: Verify the build.** `make web && make build && ./bin/artio serve --no-open`, then
  `curl -s http://127.0.0.1:7777/ -H 'Host: 127.0.0.1:7777' | grep -c '<div id="root">'` → `1`.
- [ ] **Step 5: Commit**, in two micro commits: `build(web): scaffold vite react app with shadcn and tanstack`
  and `build: build and embed web UI, run web checks in CI`.

---

### Task 2: Typed API client, queries and session gate

**Files:**
- Create: `web/src/api/{schema.d.ts,client.ts,queries.ts,mutations.ts}`, `web/src/lib/capabilities.ts`
- Create: `web/src/components/session-gate.tsx`, `web/src/test/{server.ts,fixtures.ts}` + `*.test.ts(x)`

**Interfaces — Produces:**
```ts
export const api: Client<paths>                                 // openapi-fetch, baseUrl "/api/v1"
export class ApiError extends Error { status: number; problem?: components["schemas"]["Problem"] }
export function unwrap<T>(r: { data?: T; error?: unknown; response: Response }): T // throws ApiError; 401 → dispatches window event "artio:unauthorized"
export const toolsQuery: () => QueryOptions<Tool[]>
export const resourceQuery: (toolId: string, kind: "marketplaces"|"plugins"|"catalog"|"skills"|"mcp", opts?: { reveal?: boolean }) => QueryOptions<...>
export const skillQuery, updatesQuery, settingsQuery
export function useOpMutation<TVars>(opts: { toolId: string; kind: Kind; mutationFn: (v: TVars) => Promise<OpResult>; toolName: string }): UseMutationResult<OpResult, ApiError, TVars>
  // onSuccess: invalidate ["tool", toolId, kind] (+ "catalog" for plugins, + ["updates"]); toast.success with "Restart <toolName> to apply." when restartHint
export function supports(tool: Tool, kind: Kind, action: Action): boolean
export function commandFor(tool: Tool, kind: Kind, action: Action, vars: Record<string,string>): string | undefined // fills {id}/{name} in Capability.command
```
- [ ] **Step 1: Write failing tests.**
  - `client.test.ts`: `401 shows session expired`. Render `<SessionGate>` with an MSW 401 on tools
    and expect the exact session-expired copy.
  - `unwrap throws ApiError with problem detail` on a 502.
  - `capabilities.test.ts`: `supports` is true and false per the fixture capability list;
    `commandFor` fills `{id}`.
  - `mutations.test.tsx`: `invalidates resource and updates on success`, using a spy on
    `queryClient.invalidateQueries`.
- [ ] **Step 2: Run `pnpm --dir web test`.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.**
  Expected: PASS.
- [ ] **Step 5: Commit:** `feat(web): add typed api client, query factories and session gate`.

---

### Task 3: Shell, navigation, theme and DataTable

**Files:**
- Create: `web/src/routes/__root.tsx`, `web/src/components/{app-sidebar,theme-provider,mode-toggle,data-table,error-state}.tsx`
- Create: tests for each

**Interfaces — Produces:**
```ts
export function DataTable<T>(props: {
  columns: ColumnDef<T>[]; data: T[]; isLoading: boolean;
  search: TableSearch; onSearchChange: (s: TableSearch) => void;  // controlled by route search params
  globalFilterPlaceholder: string; toolbar?: ReactNode; facets?: { columnId: string; title: string; options: { label: string; value: string }[] }[]
}): JSX.Element
export const tableSearchSchema = z.object({ q: z.string().optional().catch(undefined), sort: z.string().regex(/^[a-zA-Z]+:(asc|desc)$/).optional().catch(undefined), f: z.record(z.string(), z.string()).optional().catch(undefined) })
export type TableSearch = z.infer<typeof tableSearchSchema>
```
- **Sidebar:** Overview, Updates (with a count badge of available items), a "Tools" group listing
  each tool, and Settings.
  - An undetected tool is shown with muted text and a tooltip carrying the undetected copy.
  - A tool links to `/tools/$toolId/plugins`, or to the first supported tab.
- **`ModeToggle`** cycles through light, dark and system.

- [ ] **Step 1: Write failing tests.**
  - `sidebar lists tools and dims undetected`.
  - `mode toggle persists to localStorage`.
  - `data table filters by q and sorts by column` (renders 3 rows; typing filters them to 1;
    clicking the header calls `onSearchChange` with `sort: "name:desc"`).
  - `ignores invalid search params`: `tableSearchSchema.parse({sort:"bad", q: 1})` gives `{}`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement** (shadcn `Sidebar`, `Table`, `Input`,
  `DropdownMenu` for facets). **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit:** `feat(web): add app shell, theme toggle and data table`.

---

### Task 4: Tool page, overview and unsupported states

**Files:**
- Create: `web/src/routes/{index.tsx,tools.$toolId.$tab.tsx}`, `web/src/components/unsupported-state.tsx` + tests

**Interfaces — Produces:**
- Route `/tools/$toolId/$tab`:
  - `validateSearch: tableSearchSchema`.
  - The loader ensures `toolsQuery`.
  - An unknown `toolId` or `tab` renders `ErrorState` with "Unknown tool" or "Unknown tab".
- **Header:** the tool name, config dir, version, and a "Check updates" button that calls
  `POST /updates/check` with `tool`.
- **Tabs:** Marketplaces, Plugins, Skills, MCP servers. Each tab renders its feature table (Tasks
  5–6), or `<UnsupportedState tool kind/>` when `!supports(tool, kind, "list")` or the tool is
  undetected.
- **Overview (`/`):** one card per tool with counts of plugins, skills and MCP servers, plus the
  count of available updates.

- [ ] **Step 1: Write failing tests.**
  - `renders unsupported state without fetching`: Pi's MCP tab shows "Pi doesn't support MCP
    servers." and MSW records no `/tools/pi/mcp-servers` request.
  - `undetected tool shows not-found copy`.
  - `tab switch updates the URL`.
  - `overview shows counts per detected tool`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit:** `feat(web): add tool page, overview and unsupported states`.

---

### Task 5: Marketplaces, plugins and skills features + confirm dialog

**Files:**
- Create: `web/src/components/confirm-action-dialog.tsx`
- Create: `web/src/features/marketplaces/{marketplaces-table,add-marketplace-dialog,columns}.tsx`
- Create: `web/src/features/plugins/{plugins-table,catalog-dialog,columns}.tsx`
- Create: `web/src/features/skills/{skills-table,skill-sheet,columns}.tsx`
- Create: tests per feature

**Interfaces — Produces:**
```ts
export function ConfirmActionDialog(props: {
  open: boolean; onOpenChange(o: boolean): void; title: string; description: string;
  command?: string; file?: string; destructive?: boolean; confirmLabel: string;
  mutation: UseMutationResult<OpResult, ApiError, void>;
}): JSX.Element
// shows "This will run:" + <code>{command}</code> or "This will edit:" + <code>{file}</code>; confirm disabled while pending; on error shows problem.title + problem.detail in <pre>; closes on success
```
Row actions (`⋯` menu), each shown only when `supports(...)`:
- **Marketplaces:** Update, Remove. The toolbar has "Add marketplace", a dialog with source type
  select, value and optional ref, validated with zod using the same rules as
  `MarketplaceSource.Validate`.
- **Plugins:** Enable/Disable (a switch in the "Enabled" column, which opens the confirm), Update
  (only when the updates report has `available` for this id), Uninstall. The toolbar has
  "Install", a dialog listing `catalog` entries not installed, with search; choosing one confirms
  `install`. Facets: Marketplace, Enabled, Updates only.
- **Skills:** View (opens the `skill-sheet`: frontmatter table plus the body rendered with
  `react-markdown` + `remark-gfm`, raw HTML disabled), Delete (hidden for `readOnly`; for
  `origin: shared` the confirm copy is "Removes the link; the shared skill stays in
  ~/.agents/skills."), Update (shared origin only).
  - The Origin badge has the variants user, plugin, shared and system.

- [ ] **Step 1: Write failing tests.**
  - `shows problem detail on failure and prevents double submit` (confirm dialog; MSW 502 with a
    Problem detail; clicking confirm twice → one request).
  - `plugin enable switch confirms with exact command`: the dialog contains
    `claude plugin enable foo@m --scope user`, built from the fixture capability `command`.
  - `install dialog lists only uninstalled catalog entries`.
  - `update action only when update available`.
  - `skill sheet renders markdown body`.
  - `delete hidden for read-only skills`.
  - `add marketplace validates github owner/repo`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** in micro commits: `feat(web): add confirm action dialog`,
  `feat(web): add marketplaces tab`, `feat(web): add plugins tab and catalog install`,
  `feat(web): add skills tab and skill viewer`.

---

### Task 6: MCP servers feature

**Files:** Create `web/src/features/mcp/{mcp-table,mcp-form-dialog,mcp-schema,columns}.tsx` + tests

**Interfaces — Produces:**
```ts
export const mcpFormSchema: z.ZodType<McpFormValues> // discriminated on transport: stdio {command (min 1), args: string[], env: {key,value}[]} | http|sse|ws {url (url()), headers: {key,value}[]}; name: /^[^\s]+$/
export function toMcpServer(v: McpFormValues, enabled?: boolean): McpServer
export function fromMcpServer(s: McpServer): McpFormValues
```
- **Table columns:** Name, Transport, Command/URL, Enabled (a switch when supported), and actions:
  Edit, Remove, Reveal secrets.
  - Reveal refetches with `reveal: true` for that row only, using
    `resourceQuery(..., { reveal: true })` with `enabled` gated per row.
- **Form:**
  - Add and edit share one dialog, with field groups that switch on transport.
  - Key/value editors are used for env and headers. Values show `••••••` as a password-style input
    with an eye toggle.
  - Submitting calls POST (add) or PUT (edit) through the confirm dialog. The `file` or `command`
    preview comes from the capability.

- [ ] **Step 1: Write failing tests.**
  - `keeps masked secrets on submit`: edit an existing server with env `K: "••••••"`, change only
    the command, submit → the PUT body has `env.K === "••••••"`.
  - `switching transport shows url and headers`.
  - `validates command required for stdio`.
  - `fromMcpServer/toMcpServer round trip`.
  - `enable switch hidden when unsupported` (Claude Code fixture).
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit:** `feat(web): add MCP servers tab with add and edit form`.

---

### Task 7: Updates and settings pages

**Files:**
- Create: `web/src/routes/{updates,settings}.tsx`, `web/src/features/updates/{updates-table,use-check-on-open}.ts(x)`, `web/src/features/settings/settings-form.tsx` + tests

**Interfaces — Produces:**
- `useCheckOnOpen()` is mounted once in `__root.tsx`. When `updatesQuery` returns `stale: true`, it
  calls `POST /updates/check` exactly once per page load, then sets `["updates"]` from the response.
- `/updates` shows a table of items with state `available` (a toggle also shows `unknown` and
  `error` items, with the error in a tooltip).
  - Columns: Tool, Kind, Ref, Current, Latest, State.
  - The row action "Update" calls the matching plugin, skill or marketplace update via
    `ConfirmActionDialog`.
  - The header has "Check now" and the last checked time.
- `/settings` has a form for port, update staleness, command timeout and per-tool overrides
  (config dir, binary, disabled).
  - Saving calls PUT and then shows a persistent banner: "Restart artio serve to apply settings."
  - The settings file path comes from the read-only `path` field of `GET /settings` (core
    Task 19).

- [ ] **Step 1: Write failing tests.**
  - `checks once on open when stale`.
  - `does not check when fresh`.
  - `updates table hides unknown by default`.
  - `settings save shows restart banner`.
  - `settings validates durations` (`"6h"` ok, `"abc"` rejected).
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement.** **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit:** `feat(web): add updates page and check-on-open`, then
  `feat(web): add settings page`.

---

### Task 8: Release pipeline and open-source docs

**Files:**
- Create: `.goreleaser.yaml`, `.github/workflows/release.yml`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`,
  `SECURITY.md`, `.github/ISSUE_TEMPLATE/{bug,feature}.yml`, `.github/pull_request_template.md`,
  `docs/screenshots/*.png`
- Modify: `README.md`

- [ ] **Step 1: Write `.goreleaser.yaml`.**
  - `before.hooks: [make web]`.
  - builds: `./cmd/artio`, goos `[darwin, linux]`, goarch `[amd64, arm64]`, `CGO_ENABLED=0`,
    ldflags setting `buildinfo.Version/Commit/Date`.
  - tar.gz archives with LICENSE and README, `checksums.txt`.
  - changelog grouped by Conventional Commit type.
- [ ] **Step 2: Write `release.yml`.** On `v*` tags: setup go and pnpm, then `goreleaser release --clean`.
- [ ] **Step 3: Verify.** `goreleaser release --snapshot --clean` → four archives in `dist/`. Run
  `dist/artio_darwin_arm64*/artio version` and check it prints the snapshot version.
- [ ] **Step 4: Commit:** `build: add goreleaser config and release workflow`.
- [ ] **Step 5: Write the docs.**
  - README: pitch, screenshots, install (release binaries; `go install …/cmd/artio@latest` gives
    the CLI with a placeholder UI page), quick start, the supported-tools capability matrix, the
    security model, and the license.
  - CONTRIBUTING: dev setup, `make` targets, commit convention, and an "Adding a tool adapter"
    walkthrough that follows the Pi adapter as the smallest example.
  - CODE_OF_CONDUCT: Contributor Covenant 2.1.
  - SECURITY: private reporting through GitHub Security Advisories, and the localhost threat model.
  - Issue and PR templates.
  - Commit: `docs: add contributing guide, code of conduct, security policy and templates`.
- [ ] **Step 6: Capture screenshots.**
  - Run `bin/artio --home <e2e fixture home> serve --no-open`.
  - Capture the overview, a plugins tab, the MCP form and the updates page with Playwright, in
    light and dark, into `docs/screenshots/`.
  - Reference them in the README. Commit: `docs: add screenshots to README`.

---

### Task 9: End-to-end UI verification

- [ ] **Step 1: Check against fixtures.**
  - `make build`, then `bin/artio --home <e2e fixture home> serve --no-open`.
  - Drive it with Playwright:
    - open the auth URL;
    - check every tool and every tab renders;
    - check Pi's MCP tab shows the unsupported copy;
    - add an MCP to OMP through the form and confirm the dialog shows `mcp.json` as the file;
    - remove it;
    - toggle the theme.
  - Record a GIF `artio-ui-walkthrough.gif`.
- [ ] **Step 2: Run the security checks with curl** against the running server:
  - no cookie → 401
  - `Host: evil.com` → 403
  - a POST with `Origin: http://evil.com` → 403
  - the cookie plus the correct Origin → 200
- [ ] **Step 3: Read-only check on the real machine.**
  - Run `bin/artio serve`.
  - Claude Code, Codex and OMP pages show the same counts as `artio … list`.
  - The updates page lists real updates. Apply one Claude plugin update through the UI only if the
    user agrees at that moment.
- [ ] **Step 4: Run `make lint test build`.** Expected: green. Report the results with their
  outputs.
