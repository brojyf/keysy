# AGENTS.md

This file provides guidance to coding agents when working with code in this directory.

## Role

`dashboard` is Keysy's web application (Vite, TanStack Router, React, TypeScript 7,
Bun). It is a client of the Go [auth service](../auth/AGENTS.md). It never calls
Supabase and never reads or stores tokens.

## Commands

Run from `dashboard/`:

```sh
bun install --frozen-lockfile
bun run dev        # http://localhost:5173, Fast Refresh; auth defaults to http://localhost:8080
bun run lint       # oxlint
bun run build      # tsc --noEmit, then vite build; URLs come from the build environment
bun run test       # node --test tests/*.test.ts, then bun test on the .tsx tests
node --test tests/vite-config.test.ts                  # one Node test file
bun test tests/session-gate.test.tsx -t "<test name>"   # one session-gate test
```

CI (`.github/workflows/ci.yml`, job `Dashboard`) runs lint, the build, the
tests, and `bun test` in `design/tokens`.

## Architecture

- `src/lib/api-client.ts` is the entry point for API calls. Each request has a 20 second timeout.
- `src/routes/__root.tsx` wraps every route in `SessionGate`
  (`src/components/session-gate.tsx`), a client component. It calls
  `{VITE_API_URL}/v0/me` with `credentials: 'include'`.
  On 401 it calls `{VITE_AUTH_URL}/v0/auth/refresh` once
  (`src/lib/session-refresh.ts`; concurrent 401s share one refresh) and
  retries. If refresh returns 401, it redirects to `/signin`, which shows the sign-in screen without the app shell. After `/v0/me`, it loads `/v0/orgs` through an identity-scoped TanStack Query and then exposes the verified user. A QueryClient created per SessionGate instance owns the organization list across page navigation; `useQuery` reads that cache without a second state copy. Sign-out, session retry, and SessionGate unmount cancel queries and clear the cache. Signed-in users on `/signin` redirect to `/orgs/{orgId}/secrets` for their first organization if they have organizations, or `/account/organizations` otherwise. With none, `/account` and its descendants show the account-only shell, and unscoped protected paths redirect to `/account/organizations`. Explicit unavailable organization IDs show an unavailable page. With organizations, accessible paths show the full shell (`Topbar`, `Rail`, page content). Logout calls `/v0/auth/logout` and redirects to `/signin`.
  There is no server-side session check.
- `src/lib/organization-queries.ts` owns the organization query and identity-scoped create/delete mutations. Hook-level handlers keep cache synchronization alive after dialogs unmount. Confirmed writes invalidate the list and replace overlapping GETs; creation adds an organization only if its ID is not already cached, preserving newer list fields. Delete returns `completed` after a 204 or `unavailable` when a successful reconciliation confirms lost access after a 404 or request error. Failed reconciliation or an organization that remains available throws an error for dialog retry. Requests still use `apiFetch`. Queries and mutations do not retry automatically; focus and reconnect do not refetch. SessionGate handles successful create/delete navigation only if the original session and route have not changed. Dialogs retain their local form, pending, and error state.
- `src/lib/inbox-queries.ts` loads `GET /v0/me/inbox` and accepts invitations through `POST /v0/invitations/{id}/accept`; the top bar shows the Inbox in both shells.
- The auth service owns the session. Its access cookie is shared with the API domain and remains HttpOnly, so
  the dashboard cannot read them. Do not add rewrites or proxies for auth paths;
  the browser calls the auth origin directly through credentialed CORS.
- `VITE_AUTH_URL` and `VITE_API_URL` are embedded at build time. `.env.production` sets both; a build-time environment variable overrides the file. `vite.config.ts` requires both for production builds and accepts only an HTTPS origin (or HTTP localhost)
  with no path, query, or fragment. Never put a server secret in a
  `VITE_*` variable.
- Route pages under `src/routes/` are stubs, except `/account`, `/orgs/{orgId}/secrets/{folder}`, `/orgs/{orgId}/people`, `/orgs/{orgId}/settings`, and `/orgs/{orgId}/audit-log`: Secrets lists folders and their recursive secret counts, and opens secret values directly in draft rows. Values stay in component state, never in the query cache, storage, or errors. Create, edit, and staged delete share one folder-scoped PATCH from the save bar. Creating from a folder list uses a relative folder/key path. Leaving with unsaved changes asks first. Select in the folder menu shows checkboxes for bulk Move and staged Delete. Move sends one or more keys to another folder with one `POST /v0/orgs/{orgId}/secrets/move`; `MovedSecretProvider` in the Secrets page owns the Undo bar, so that it stays across folders and after the source folder becomes empty, and drops it on an organization change. Move and Undo are disabled while any moved key has an unsaved change in the open folder. Undo is also disabled while an unsaved draft would take any moved key in the source folder. The sidebar searches folders and keys in the cached folder list. `src/lib/secret-drafts.ts` holds the key and folder rules, which must match the api; Audit log lists `GET /v0/orgs/{orgId}/audit-log` through `src/lib/audit-log-queries.ts`, with chip search (`actor:`, `action:`, `time:`, and free text after 300 ms), a `to` snapshot per search, cursor paging (10 per page, total capped at 100), and the Loading › Audit log table skeleton. Members lists `GET /v0/orgs/{orgId}/members` through `src/lib/member-queries.ts` with local search and name sort inside the People sidebar (the rail item is labeled People), shows the Loading › Members table skeleton while it loads, and removes a member with `DELETE /v0/orgs/{orgId}/members/{userId}` after a confirmation dialog (403/404 close the dialog and refetch; other failures show an inline error); Account General uses the session user and `PATCH /v0/me`; Organizations uses `/v0/orgs` data; Sessions uses `GET /v0/me/sessions` through `src/lib/session-queries.ts`, shows the Loading › Sessions table skeleton while it loads, and revokes other sessions with `DELETE /v0/me/sessions/{sessionId}` after a confirmation dialog. Organization and session tables use local search and sort. Organization pages live under `/orgs/{orgId}/...`. SessionGate resolves the URL ID against verified memberships and shares that organization with Topbar, Rail, and Settings; an unavailable ID never falls back to another organization. Legacy unscoped page paths redirect to the first organization. `/members` and `/orgs/{orgId}/members` redirect to their `/people` equivalents. Settings lets its owner call `DELETE /v0/orgs/{orgId}` after confirming its name. Successful deletion removes it from the query cache and routes to `/orgs/{nextOrgId}/secrets` or `/account/organizations`. Settings also lets its owner rename it with `PATCH /v0/orgs/{orgId}`. Admins and developers leave it with `POST /v0/orgs/{orgId}/leave` after a confirmation dialog; 204 and 404 route like deletion, and other failures, including 409 after a stale role, refresh organizations and show an inline error. Notifications and scope controls remain unavailable. `/` redirects to `/secrets`.
- Styling is plain CSS. Tokens live in `design/tokens/tokens.css`, which
  `src/app/globals.css` imports. Tailwind is not installed.
  Read `design/tokens/` before any UI or styling change.
  The Figma design reference is in `design/dashboard/README.md`.
- File names are kebab-case. Shared UI lives in `src/components/`.
- Pages show load errors with `LoadFailed` (`src/components/load-failed.tsx`). Secrets keeps its loaded data when a refresh fails.
- Overlays use `<dialog>` or `popover`. Keyboard shortcuts (`src/lib/keyboard-shortcuts.ts`) are blocked only while one of these is open.
- Folder audit links set the audit log's initial search with `q`.
- Tests use `bun:test` with happy-dom. They mock router navigation and `fetch`.
