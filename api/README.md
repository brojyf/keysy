# Keysy API

Go, Gin, and GORM service. `GET /v0/me` returns the authenticated user's ID,
email, profile display name, agent auto-apply preference, optional Google avatar, and
purge time while account deletion is pending. `PATCH /v0/me` updates the display
name or agent auto-apply preference and returns the same profile.
`DELETE /v0/me` schedules account deletion and revokes all sessions. Owners must first transfer or delete their orgs. Repeated requests retain the original deletion time and revoke sessions again.
`POST /v0/me/cancel-deletion` clears a pending account deletion; it returns 204 even when none is pending, and 401 when the account was purged.
Neither profile response includes memberships. A missing profile row means
the account was purged, so the `/v0/me` routes return 401. This service does not refresh sessions.

`GET /v0/orgs` returns an array of `{id, name, role, memberCount}` for the
current user's memberships in active orgs. `memberCount` counts all members in each org.
Results are sorted by name and then ID ascending. No memberships returns `[]`.
Accounts scheduled for deletion get an empty array.
`POST /v0/orgs` accepts only `{name}` in a UTF-8 JSON body of at most 1024 bytes.
Names are trimmed, then must contain 1 to 32 Unicode code points without null
characters. Duplicate names are allowed. The org and the current user's `owner` membership are
created in one transaction; accounts scheduled for deletion receive `403 ACCOUNT_DELETING`. Success returns `201` with `{id, name}`.
`PATCH /v0/orgs/{orgId}` renames an org. The body has one field, `name`, with the same rules as create.
Only an owner of an active org can rename it. Success returns `200` with `{id, name}`; missing, deleted,
and non-owner targets return `404 ORG_NOT_FOUND`.
`DELETE /v0/orgs/{orgId}` accepts only an org UUID in the path. Only an owner of that org can delete it.
It permanently deletes the org, its memberships, and its audit events. It returns `204` with no response body.
User accounts and profiles remain. Missing, deleted, and non-owner targets return `404 ORG_NOT_FOUND`, including owner retries.
`GET /v0/orgs/{orgId}/members` accepts only an org UUID in the path. Any member of an active org gets `200`
with `[{userId, name, email, role, deleting}]`; `name` is the profile display name and `email` is the profile email.
Members whose profiles are scheduled for deletion are listed with `deleting: true`. The order is not specified; clients sort the list.
Missing, deleted, and non-member targets return `404 ORG_NOT_FOUND`.
Callers with soft-deleted profiles also get `404 ORG_NOT_FOUND`.
`GET /v0/orgs/{orgId}/invitations` lets any member of an active org list its pending and expired
invitations as `[{id, email, role, status, expiresAt}]`. Invitee names and profiles are not returned.
`expiresAt` is `started_at + 7 days` in UTC. `status` is `expired` when `expiresAt` is at or before
the database's current time; otherwise it is `pending`. The order is not specified; clients sort the list. No invitations returns `[]`.
Missing and deleted orgs, non-members, and callers with soft-deleted profiles return `404 ORG_NOT_FOUND`.
Permanent resource cleanup is tracked in
[issue #120](https://github.com/brojyf/keysy/issues/120).
The org routes above reject query strings. GET and DELETE also reject request bodies.

`POST /v0/orgs/{orgId}/leave` lets an admin or developer leave the org.
It locks the org row FOR KEY SHARE before the caller's member row.
It deletes the membership and writes a `member_left` audit event in the same transaction.

`GET /v0/orgs/{orgId}/audit-log` reads from `public.audit_events`.
Owners and admins get up to 10 events per page, newest first. Developers receive an empty page.
Non-members receive `404 ORG_NOT_FOUND`. If the audit query fails, the API returns `500 INTERNAL_ERROR`.
The response includes `total`, `totalCapped`, and `nextCursor`. The count is capped at 100.
Pass `nextCursor` as `after` to get the next page.

`GET /v0/me/inbox` returns pending invitations for the current user, newest first.
It returns an empty array while account deletion is pending. There is no pagination.
The route rejects query strings and request bodies.

`GET /v0/invitations/{invitationId}` returns a pending invitation for the matching profile email as `{id, orgName, role, invitedByEmail}`.
A different email receives `403 INVITATION_ACCOUNT_MISMATCH`; an unavailable invitation returns `404 INVITATION_NOT_FOUND`.
The route rejects query strings and request bodies.

`POST /v0/invitations/{invitationId}/accept` lets the matching invitee accept a pending invitation.
It returns `200` with `{id, name, role, memberCount}`, the same as a `GET /v0/orgs` item, deletes the invitation, and writes a `member_joined` audit event in the same transaction when it creates a membership. The inviter is the actor and the invitee is the target.
Repeated requests and unavailable invitations return `404 INVITATION_NOT_FOUND`. Accounts scheduled for deletion receive `403 ACCOUNT_DELETING`.
The route rejects query strings and request bodies.

`GET /v0/me/sessions` returns an array of `{id, client, device, lastUsedAt, current}`
for the current user's unexpired sessions in `auth.sessions` and unexpired CLI tokens, newest first.
For `web`, `device` is `<Browser> on <OS>` from the user agent, or `Unknown device`, and
`lastUsedAt` is the last token refresh, or the sign-in time. For `cli`, `device` is the name that the CLI sent.
`lastUsedAt` is in RFC 3339 UTC. `current` marks the session in the JWT `session_id` claim.
`DELETE /v0/me/sessions/{sessionId}` accepts only a session or CLI token UUID in the path and
deletes that session and its refresh tokens, or that CLI token; it returns `204`. The current session
returns `409 CURRENT_SESSION`; missing and other users' sessions return
`404 SESSION_NOT_FOUND`. Access tokens of a revoked web session stay valid until they expire.
Both routes reject query strings and request bodies.

`internal/clilogin` signs in the CLI. The CLI opens the dashboard with a PKCE S256 challenge. `POST /v0/cli/authorize` (web session) stores the
challenge and returns a code such as `WDJB-MJHT`. `POST /v0/cli/token` (no session) takes `{codeVerifier, code, deviceName}`, deletes the login,
and returns a static `keysy_cli_` token once. A code expires after 10 minutes, works once, and allows 5 wrong attempts.
`DELETE /v0/cli/token` signs out the CLI that calls it.
The database stores an HMAC of the code, keyed by a key derived from `OAUTH_COOKIE_KEY`, and a SHA-256 hash of the token. Never log codes, verifiers, or tokens.
A request with an `Authorization` header is a CLI request; its cookies are ignored. The token expires after 30 days without use, and a deleted token
stops working at once. `last_used_at` is written at most once per hour. `cliRoutes` in `internal/router/router.go` lists the only session routes
that accept a CLI token; every other route returns `403 CLI_FORBIDDEN`. Add a route there only when the CLI needs it.

## Configuration

Copy `.env.example` to ignored `.env.local` for Air. Direct runs require exported
variables. `PORT` defaults to 8081. `DATABASE_URL` must be a PostgreSQL URL with
permission to SELECT and UPDATE `public.profiles`, plus SELECT, INSERT, UPDATE, and DELETE on
`public.orgs`, `public.members`, `public.invitations`, `public.cli_login_requests`, `public.cli_tokens`, and `public.outbox`, plus SELECT and INSERT on
`public.audit_events`. The role needs EXECUTE on
`public.list_user_sessions(uuid)`, `public.revoke_user_session(uuid, uuid)`, and
`public.revoke_all_user_sessions(uuid)`. Row locks (SELECT FOR UPDATE, FOR SHARE, and FOR KEY SHARE) require UPDATE on the locked table.
These `SECURITY DEFINER` functions are the only access to `auth.sessions`. The backend role must bypass RLS because
these org tables have RLS enabled without direct-client policies. Keep this
connection server-side; org queries enforce the authenticated user ID.
Use Supabase's direct or session pooler
connection (port 5432); the transaction pooler (port 6543) breaks prepared statements. `SUPABASE_URL` requires HTTPS.
`WEB_APP_URL` requires HTTPS except `http://localhost`; its exact origin is
allowed for credentialed GET, POST, PATCH, and DELETE requests and OPTIONS preflight.
Preflight accepts the same four methods on every route; the router answers unsupported
methods.
CORS allows only the `Content-Type` request header.
`OAUTH_COOKIE_KEY` must decode from Base64 to 32 bytes and match auth's key.
Never commit secrets.

The API writes audit events to `public.audit_events` in the same transaction as the change.
The outbox carries email payloads with `to` and a `template` object containing `id` and `variables`.

Production uses `https://api.keysy.net` and `https://dashboard.keysy.net/`.
The dashboard's `.env.production` sets `VITE_API_URL`.
Local development uses `http://localhost:8081` and `http://localhost:5173/`.

The API reads only the sealed `__Secure-keysy-access` cookie, or `keysy-access`
when `WEB_APP_URL` is HTTP localhost. Both use `__Secure-keysy-access` as AES-GCM
AAD. JWT verification uses cached Supabase JWKS at
`${SUPABASE_URL}/auth/v1/.well-known/jwks.json`, requires ES256, the Supabase
`/auth/v1` issuer, `authenticated` audience, expiration, and a `session_id` claim. Bearer tokens are
not accepted. Responses use `Cache-Control: no-store`.

## Run and verify

Install Air with `go install github.com/air-verse/air@v1.67.4`, then run `air`.
Air loads `.env.local` and rebuilds into ignored `tmp/`. Do not overwrite an
existing local file or regenerate the shared cookie key on restart.

```sh
go run .
gofmt -l .
go vet ./...
go test -race -cover -p 1 ./...
go build ./...
```

Middleware order: telemetry → recovery → requestid → log → timeout → CORS → session → handler.
Request IDs are always new UUIDs. JSON logs go to stdout and contain only
request_id, user_id, method, route template, status, and duration_ms. The fixed
10-second timeout cancels the request context; it does not interrupt handlers or
replace an already written response. Database queries use that context.
When `OTEL_EXPORTER_OTLP_ENDPOINT` is set, the service exports traces, metrics,
and logs over OTLP/HTTP to the collector in `../otel`. Without it, nothing is
exported. Server spans and the `http.server.request.duration` histogram carry
only the method, route template, status, and request ID. JWKS fetches and
database queries (without query variables) are child spans. Incoming trace
headers are ignored and outgoing requests carry none. Logs keep going to stdout.
Tests use local JWKS servers, fake profile, org, and session stores, and SQL mocks for
org transactions and user-scoped queries, with no live services.
