# AGENTS.md

`api` is Keysy's application API (Go, Gin, GORM). Keep the service small:
configuration, middleware, profile lookup and update, session list/revoke,
org list/create/delete, the org member and invitation lists, secret saves and moves, and single secret value reads.
`DELETE /v0/me` schedules account deletion and revokes all sessions unless the user owns an org.
`POST /v0/me/cancel-deletion` clears a pending account deletion; it returns 204 even when none is pending, and 401 when the account was purged.
`PATCH /v0/me` updates the display name or agent auto-apply preference.
`GET /v0/me/sessions` lists the current user's active web and CLI sessions from
`auth.sessions` and marks the current one by the JWT `session_id`.
`DELETE /v0/me/sessions/{sessionId}` deletes one of the user's other sessions.
The current session returns 409; missing and other users' sessions return 404.
Existing access tokens of a revoked session stay valid until they expire.
`GET /v0/orgs` lists the current user's active orgs, roles, and total member counts.
`POST /v0/orgs` creates the org and its owner membership in one transaction.
`PATCH /v0/orgs/{orgId}` updates `name` only for an active org owned by the user; other targets return 404.
`GET /v0/orgs/{orgId}/members` lists every member's name, email, and role for any member of an active org.
Members scheduled for deletion are listed with `deleting: true`. The order is not specified. Missing, deleted, and non-member targets,
and callers scheduled for deletion, return 404.
`DELETE /v0/orgs/{orgId}/members/{userId}` lets owners remove admins and developers and admins remove developers.
Members scheduled for deletion can be removed. Self, owner, and other disallowed targets return 403;
non-member targets return 404 MEMBER_NOT_FOUND. One transaction locks the org row FOR KEY SHARE, then both member rows in user_id order. It deletes the member and writes a `member_removed` audit event.
`PATCH /v0/orgs/{orgId}/members/{userId}` lets the owner change admins and developers between `admin` and `developer`.
Non-owner callers and the owner target return 403 MEMBER_ROLE_FORBIDDEN; targets scheduled for deletion return 409 MEMBER_DELETING;
the same role returns the member unchanged. A role change writes a `member_role_changed` audit event. The same role writes no event. One transaction locks the target's profile FOR SHARE, the org row, then both member rows in user_id order.
`POST /v0/orgs/{orgId}/leave` lets admins and developers leave; owners get 409 ORG_OWNER. Missing orgs, non-members, callers scheduled for deletion, and repeat requests return 404 ORG_NOT_FOUND.
One transaction locks the org row FOR KEY SHARE before locking the caller's member row. It deletes the member and writes a `member_left` audit event.
`POST /v0/orgs/{orgId}/transfer-ownership` with `{"userId"}` lets the owner make another member the owner and become an admin; it returns 204.
A successful transfer writes an `owner_transferred` audit event.
Non-owner callers and the caller as target return 403 OWNER_TRANSFER_FORBIDDEN; targets scheduled for deletion return 409 MEMBER_DELETING.
It takes the role change locks, then demotes the caller before promoting the target, because `members_one_owner_per_org` is checked per statement.
Owner transfer, role changes, and scope changes must reject members scheduled for deletion: in the write transaction,
select the target's profile with `deleted_at IS NULL FOR SHARE`, as `POST /v0/orgs` does. Test both orders against
account deletion.
`GET /v0/orgs/{orgId}/invitations` lists pending and expired invitations for any org member.
Each item contains id, email, role, and status. Seven days after started_at, status becomes expired.
The order is not specified. No invitations returns an empty array. Missing and deleted orgs,
non-members, and callers with soft-deleted profiles return 404.
Accepting an invitation writes a `member_joined` audit event in the same transaction when it creates a membership.
It locks the caller's profile FOR SHARE, the org row FOR KEY SHARE, and the invitation FOR UPDATE, then inserts the member.
`DELETE /v0/orgs/{orgId}` lets an owner permanently delete an org. The delete cascades to memberships and audit events.
User accounts and profiles remain. Missing, deleted, and non-owner targets return 404.
Lock the profile first, then the org row, then invitation or member rows. Invitation acceptance follows this order; org deletion locks the org row FOR UPDATE before cascading to invitations and members; `public.purge_deleted_accounts()` locks profiles FOR UPDATE and org rows FOR KEY SHARE in ID order before deleting members. The `delete-old-invitations` job locks org rows, and `public.delete_idle_sessions()` locks profiles, FOR KEY SHARE in ID order before deleting. Locking an invitation or member row before the org row can deadlock with org deletion.
`PATCH /v0/orgs/{orgId}/secrets` saves one folder: `{"folder", "changes": [{"key", "newKey"?, "value"?, "delete"?}]}`, at most 1000 changes and 1 MiB.
Only owners and admins can save; developers get 403 SECRETS_FORBIDDEN until services exist. One transaction locks the org row FOR NO KEY UPDATE,
which serializes saves per org without blocking member changes (FOR KEY SHARE), then the caller's member row FOR KEY SHARE. It applies deletes,
then renames, then values. A secret keeps its ID across renames and value changes. Each value gets a new DEK (AES-256-GCM, AAD = `org_id/secret_id`),
and one `POST /v0/wrap` call to kms wraps all DEKs inside the transaction. `MaxChanges` must not exceed `MaxItems` in `kms/internal/deks`, because one save sends one wrap request. A rename alone does not call kms. Never log values, DEKs, or wrapped DEKs.
A secret can have a note of at most 60 characters and an expiry date. Both are stored as plain text, and the date does not block reads.
The list returns them in `details`, only for keys that have one. A change to only these records the key as `changed` and does not call kms.
A save that changes secrets updates the folder timestamp in the same transaction.
A folder stays after its last secret is deleted. It is listed with no keys, and it still counts as a subfolder of its parents.
A save that changes something writes one `secrets_updated` audit event with the folder and the `added`, `changed`, `renamed`, and `deleted` key names, never values.
`POST /v0/orgs/{orgId}/secrets/move` moves 1 to 1000 keys with `{"keys", "folder", "toFolder"}`, all or none. It takes the save locks and role check,
changes only `secrets.folder_id` (no kms call), never creates a folder or overwrites a key, and applies the folder rule to the target after the update.
The source folder row stays, so the reverse move works. It updates both folder timestamps and writes one `secret_moved` audit event with `keys` and `to`.
`GET /v0/orgs/{orgId}/secrets/value` returns one plaintext value to owners and admins using the folder and key query parameters.
One SELECT reads the caller role and secret row without a transaction or locks. One `POST /v0/unwrap` item uses AAD `org_id/secret_id`.
Developers get 403 SECRETS_FORBIDDEN; missing membership gets 404 ORG_NOT_FOUND and a missing secret gets 404 SECRET_NOT_FOUND.
KMS failures return 503 SECRETS_UNAVAILABLE, forwarding Retry-After on 429. OPEN_FAILED or GCM open failure returns 500 and logs only the secret ID.
Never log values, keys, folder paths, DEKs, or wrapped DEKs. Reads are not audited yet.
`DATABASE_URL` needs SELECT and UPDATE on `public.profiles`, plus SELECT and
INSERT on `public.orgs` and `public.members`, UPDATE and DELETE on `public.orgs` and `public.members`, SELECT on `public.invitations`, SELECT, INSERT, and UPDATE on `public.folders`, SELECT, INSERT, UPDATE, and DELETE on `public.secrets`, SELECT and INSERT on `public.audit_events`, and
EXECUTE on `public.list_user_sessions(uuid)` and
`public.revoke_user_session(uuid, uuid)` and `public.revoke_all_user_sessions(uuid)`.
`api` needs only INSERT on `public.outbox`.
Profile row locks use SELECT FOR UPDATE and SELECT FOR SHARE and require UPDATE on `public.profiles`. The backend database role must
bypass RLS; direct client access remains blocked. CORS allows GET, POST,
PATCH, and DELETE with only the `Content-Type` request header. Use English for
all repository content. Keep `../openapi/api.yaml` in sync with implemented routes.

`KMS_URL` and `KMS_INTERNAL_KEY` are required; `api` calls kms with a 5 s timeout from the request context, sends the key in `X-Internal-Key` and the request ID in `X-Request-ID`, and never follows redirects. A kms failure returns 503 SECRETS_UNAVAILABLE.
`GET /v0/orgs/{orgId}/audit-log` reads `public.audit_events` for owners and admins. Developers receive an empty page.
Missing orgs and non-members receive 404. A failed audit query returns 500 INTERNAL_ERROR. Never log audit filters.
Writers insert events in the business transaction. Each event has an actor email, action, nullable target, and a JSON object for details.
`member_removed`, `member_role_changed`, `owner_transferred`, and `member_joined` use the member's email as the target.
`secrets_updated` uses the folder path, and `secret_moved` uses the source folder path. For `member_joined` the actor is the inviter. `mapDetails` keeps a fixed set of keys per action.

The outbox carries email payloads with `to` and a `template` object containing `id` and `variables`.
`notify` reads the rows and sends them. Never log outbox payloads.

Register every route in `internal/router/router.go`; `main.go` only starts the service.

Run `gofmt -l .`, `go vet ./...`, `bash ../.github/scripts/test-api-postgres.sh`, and
`go build ./...`. Air loads ignored `.env.local` and serves on port 8081.
CI's API job runs the same script, vet, and build. Tests must not call live services.
The script applies the Supabase migrations to a Docker container and runs
`go test -race -cover -p 1 ./...` against it. Store integration tests use the real
schema through `internal/pgtest`; never create tables in a test. They share one
database, so packages run one at a time.

Keep telemetry → recovery → requestid → log → timeout → CORS → session → handler order.
Telemetry spans and metrics follow the same rule as logs: method, route template,
status, and request ID only. Set no OpenTelemetry propagator.
Log the cause of every 5xx response with `slog.ErrorContext(ctx, "<action> failed", "error", err)` where the handler answers.
Never log raw paths, queries, headers, cookies, bodies, or JWT errors. Trust no
incoming request ID or proxy. Authenticate only sealed access cookies and
sealed CLI bearer tokens, with the same key and AADs as auth. The CLI can call only the
routes in `cliRoutes` (`internal/router`); every new route is closed to it by default. Verify JWTs locally with cached JWKS and
strict ES256, issuer, audience, and expiration checks. Sensitive responses use
no-store. Use request contexts for GORM queries. Do not add session refresh logic.
