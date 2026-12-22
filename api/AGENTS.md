# AGENTS.md

`api` is Keysy's application API (Go, Gin, GORM). Keep the service small:
configuration, middleware, profile lookup and update, session list/revoke,
org list/create/delete, the org member and invitation lists, secret saves, and single secret value reads.
`DELETE /v0/me` schedules account deletion and revokes all sessions unless the user owns an org.
`POST /v0/me/cancel-deletion` clears a pending account deletion; it returns 204 even when none is pending, and 401 when the account was purged.
`PATCH /v0/me` updates the display name or agent auto-apply preference.
`GET /v0/me/sessions` lists the current user's active web sessions from
`auth.sessions` and CLI tokens from `public.cli_tokens`, and marks the current one by the JWT `session_id`.
`DELETE /v0/me/sessions/{sessionId}` deletes one of the user's other sessions or CLI tokens.
The current session returns 409; missing and other users' sessions return 404.
Existing access tokens of a revoked web session stay valid until they expire.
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
`DELETE /v0/orgs/{orgId}` lets an owner permanently delete an org. The delete cascades to memberships and audit events.
User accounts and profiles remain. Missing, deleted, and non-owner targets return 404.
`PATCH /v0/orgs/{orgId}/secrets` saves one folder: `{"folder", "changes": [{"key", "newKey"?, "value"?, "delete"?}]}`, at most 1000 changes and 1 MiB.
Only owners and admins can save; developers get 403 SECRETS_FORBIDDEN until services exist. One transaction locks the org row FOR NO KEY UPDATE,
which serializes saves per org without blocking member changes (FOR KEY SHARE), then the caller's member row FOR KEY SHARE. It applies deletes,
then renames, then values. A secret keeps its ID across renames and value changes. Each value gets a new DEK (AES-256-GCM, AAD = `org_id/secret_id`),
and one `POST /v0/wrap` call to kms wraps all DEKs inside the transaction. A rename alone does not call kms. Never log values, DEKs, or wrapped DEKs.
A save that changes something writes one `secrets_updated` audit event with the folder and the `added`, `changed`, `renamed`, and `deleted` key names, never values.
`GET /v0/orgs/{orgId}/secrets/value` returns one plaintext value to owners and admins using the folder and key query parameters.
One SELECT reads the caller role and secret row without a transaction or locks. One `POST /v0/unwrap` item uses AAD `org_id/secret_id`.
Developers get 403 SECRETS_FORBIDDEN; missing membership gets 404 ORG_NOT_FOUND and a missing secret gets 404 SECRET_NOT_FOUND.
KMS failures return 503 SECRETS_UNAVAILABLE, forwarding Retry-After on 429. OPEN_FAILED or GCM open failure returns 500 and logs only the secret ID.
`GET /v0/orgs/{orgId}/secrets/values` returns all values of the folder in the `folder` query parameter, as `{"values": {"KEY": "value"}}`, with the same roles and KMS errors.
It returns all values or none, from one snapshot. A folder without secrets gets 404 FOLDER_NOT_FOUND. Each read writes one `secrets_read` audit event first; if that fails, it returns no values. Single value reads are not audited.
Never log values, keys, folder paths, DEKs, or wrapped DEKs. Reads are not audited yet.
`DATABASE_URL` needs SELECT and UPDATE on `public.profiles`, plus SELECT and
INSERT on `public.orgs` and `public.members`, UPDATE and DELETE on `public.orgs` and `public.members`, SELECT on `public.invitations`, SELECT and INSERT on `public.folders`, SELECT, INSERT, UPDATE, and DELETE on `public.secrets`, `public.cli_login_requests`, and `public.cli_tokens`, SELECT and INSERT on `public.audit_events`, and
EXECUTE on `public.list_user_sessions(uuid)` and
`public.revoke_user_session(uuid, uuid)` and `public.revoke_all_user_sessions(uuid)`.
The outbox relay needs SELECT, UPDATE, and DELETE on `public.outbox`; FOR UPDATE requires UPDATE.
Profile row locks use SELECT FOR UPDATE and SELECT FOR SHARE and require UPDATE on `public.profiles`. The backend database role must
bypass RLS; direct client access remains blocked. CORS allows GET, POST,
PATCH, and DELETE with only the `Content-Type` request header. Use English for
all repository content. Keep `../openapi/api.yaml` in sync with implemented routes.

`KMS_URL` and `KMS_INTERNAL_KEY` are required; `api` calls kms with a 5 s timeout from the request context, sends the key in `X-Internal-Key` and the request ID in `X-Request-ID`, and never follows redirects. A kms failure returns 503 SECRETS_UNAVAILABLE.
`GET /v0/orgs/{orgId}/audit-log` reads `public.audit_events` for owners and admins. Developers receive an empty page.
Missing orgs and non-members receive 404. A failed audit query returns 500 INTERNAL_ERROR. Never log audit filters.
Writers insert events in the business transaction. Each event has an actor email, action, nullable target, and a JSON object for details.
`member_removed`, `member_role_changed`, `owner_transferred`, and `member_joined` use the member's email as the target.
`secrets_updated` and `secrets_read` use the folder path. For `member_joined` the actor is the inviter. `mapDetails` keeps a fixed set of keys per action.

The outbox carries email payloads with `to` and a `template` object containing `id` and `variables`.
The outbox relay (`internal/outbox`) runs only when `KAFKA_BROKERS` is set; then `KAFKA_USERNAME`,
`KAFKA_PASSWORD`, and `KAFKA_CA_FILE` are required. It connects with TLS and SASL/SCRAM-SHA-512 and trusts the Aiven
project CA in `KAFKA_CA_FILE` (`../deploy/aiven-ca.pem`, copied into the image at `/etc/keysy/aiven-ca.pem`).
In one transaction it locks up to 100 rows with FOR UPDATE SKIP LOCKED, publishes them, waits for every
acknowledgment, and deletes the acknowledged ones. Each record goes to topic `keysy.<type>` with the payload as its value,
`created_at` as its timestamp, the `event_id` in header `id`, and no key. Never log outbox payloads.

`internal/clilogin` signs in the CLI. The CLI opens the dashboard with a PKCE S256 challenge. `POST /v0/cli/authorize` (web session) stores the
challenge and returns a code such as `WDJB-MJHT`. `POST /v0/cli/token` (no session) takes `{codeVerifier, code, deviceName}`, deletes the login,
and returns a static `keysy_cli_` token once. A code expires after 10 minutes, works once, and allows 5 wrong attempts.
`DELETE /v0/cli/token` signs out the CLI that calls it.
The database stores an HMAC of the code, keyed by a key derived from `OAUTH_COOKIE_KEY`, and a SHA-256 hash of the token. Never log codes, verifiers, or tokens.
A request with an `Authorization` header is a CLI request; its cookies are ignored. The token expires after 30 days without use, and a deleted token
stops working at once. `last_used_at` is written at most once per hour. `cliRoutes` in `internal/router/router.go` lists the only session routes
that accept a CLI token; every other route returns `403 CLI_FORBIDDEN`. Add a route there only when the CLI needs it.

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
Never log raw paths, queries, headers, cookies, bodies, or JWT errors. Trust no
incoming request ID or proxy. Authenticate browsers only by sealed access cookies with the
same key and full-name AAD as auth, and the CLI only by its token. Verify JWTs locally with cached JWKS and
strict ES256, issuer, audience, and expiration checks. Sensitive responses use
no-store. Use request contexts for GORM queries. Do not add session refresh logic.
