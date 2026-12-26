# AGENTS.md

This file provides guidance to coding agents when working with code in this directory.

## Role

`auth` is Keysy's authentication service (Go and Gin). It signs users in with
Google and manages their sessions. Supabase Auth is the identity store, but
clients never call Supabase directly: only this service talks to Supabase Auth.
The browser visits only Keysy and Google.

The service serves the dashboard and the CLI, and is planned to serve the browser
extension. `openapi/auth.yaml`
documents the HTTP API; keep it in sync when routes, status codes, or error
codes change. It leaves out `GET /v0/auth/cli/assets/*`, because these are static
files. `README.md` covers cookies, configuration, and local setup.

## Commands

Run from `auth/`:

```sh
air                          # dev: loads .env.local, rebuilds and restarts on :8080
go run .                     # direct run; export env vars first (no .env loading)
go test -race -cover ./...
go test -race ./internal/login -run TestName   # single test
go vet ./...
go build ./...
gofmt -l .
```

CI (`.github/workflows/ci.yml`, job `Auth`) runs `go test -race`, `go vet`, and
`go build`. Tests use local fake Google and Supabase servers; nothing calls live
services.

## Architecture

- `main.go` wires configuration, the Google OAuth client, and the Gin router.
  It uses telemetry, recovery, generated request IDs, and JSON request logs with route
  templates only, because callback URLs carry authorization codes. When
  `OTEL_EXPORTER_OTLP_ENDPOINT` is set, spans, metrics, and logs go to `../otel`;
  spans carry the same fields as the request log. No propagator is set, so
  Supabase and Google never receive trace headers. It trusts no proxies and sets strict server timeouts.
- `internal/config` reads environment variables and rejects unsafe values at
  startup. Browser URLs (`AUTH_URL`, `WEB_APP_URL`) must be HTTPS, except
  `http://localhost`. `SUPABASE_URL` must always be HTTPS.
  `OAUTH_COOKIE_KEY` must decode to 32 bytes.
- `internal/login` holds all HTTP behavior on one `Handler`:
  - Sign-in is a server-side authorization code flow with state, PKCE S256, and
    a hashed OIDC nonce. The transaction lives in a ten-minute encrypted cookie.
  - The callback exchanges the Google code, then passes the Google ID token to
    Supabase (`supabase.go`) to create the Supabase session.
  - Supabase access and refresh tokens never reach browser JavaScript. They are
    stored in encrypted `HttpOnly` cookies (AES-256-GCM, random nonce, cookie
    name as additional authenticated data).
  - The dashboard reads the current user from the API's `GET /v0/me` route.
  - `POST /v0/auth/refresh` exchanges the refresh cookie with Supabase and
    sets both token cookies again (Supabase rotates the refresh token). A
    rejected refresh token returns 401 and clears the dashboard OAuth, access,
    and refresh cookies.
  - `POST /v0/auth/logout` revokes only the current Supabase session
    (`scope=local`) and clears the same three cookies. Without a valid access
    cookie, it refreshes first so it can still revoke the session.
    `logoutTimeout` covers up to three upstream calls and must stay below the
    20 s server write timeout.
  - CLI sign-in (`cli.go`) starts at `GET /v0/auth/cli` with the CLI's own PKCE
    challenge. The callback does not exchange the Google code. It puts it in a
    sealed code and asks the user to authorize the CLI. The browser then takes the
    code to `127.0.0.1` on the CLI's `port`.
    `POST /v0/auth/cli/token` checks the CLI verifier, then exchanges the Google
    code for a separate Supabase session. No server state is needed, because
    Google accepts its code only once. The CLI answers the browser only after
    sign-in ends, so `GET /v0/auth/cli/done` shows the real result.
    `assets/tokens.css` is a copy of `design/tokens/tokens.css`, because the
    Docker build has only `auth/`. Run `go generate ./...` after the tokens change.
    `assets/page.css` and `assets/sign-in-dots.png` follow `button.css`,
    `dialog.css` (the `.confirm-phrase` chip), `sign-in.css`, and
    `sign-in-dots.png` in `dashboard/src/components/`. No test compares them, so
    update them together.
  - `POST /v0/auth/cli/logout` takes the refresh token and refreshes first, so an
    expired access token cannot leave the session active.
  - Credentialed CORS is allowed only for logout and refresh, and only from the
    exact origin of `WEB_APP_URL`.

## Invariants

Keep these unless the user approves a design change:

- Auth and dashboard are different origins on the same site
  (`auth.keysy.net`, `dashboard.keysy.net`). The access cookie is `__Secure-keysy-access` with `Domain=keysy.net`.
  Refresh and OAuth cookies remain host-only with the `__Host-` prefix. All
  cookies use `Secure`, `HttpOnly`, and `SameSite=Lax`. Only HTTP localhost
  drops `Secure` and both prefixes, with no Domain. `COOKIE_DOMAIN` must be
  empty locally and must contain the auth host in production.
- Reject a bad origin, method, header, or cookie before any Supabase call.
- Do not put tokens, authorization codes, or upstream error text in response
  bodies or logs. Sensitive responses use `no-store` and `no-referrer`.
  The HTTP client does not follow upstream redirects.
- Log the cause of every 5xx response with `slog.ErrorContext`: the upstream
  status, a fixed reason, or the network error. Unwrap `url.Error` first, because it holds the URL.
- All replicas share one `OAUTH_COOKIE_KEY`. Changing it invalidates all
  existing cookies.
- Check the CLI verifier before using the Google code, so a wrong code or a
  stolen code does not use it up.
- Seal every token sent to the CLI. Codes, CLI access tokens, CLI refresh tokens,
  and browser cookies each have their own AAD, so none can replace another.
- Never skip the Authorize step. Any program can start a CLI sign-in, so the user
  must confirm it (RFC 8252, section 8.6).
- Take only a port from the CLI, never a host or URL. The code must go only to
  `127.0.0.1`.
- Only a Supabase 400 rejects a refresh token. The gateway returns 401 for a wrong API key.
- CLI and dashboard sign-in use separate transaction cookies. The callback clears only the matching cookie.
- `readCLIBody` restarts the write deadline, so a slow body does not use up reply time.
- Only auth reads the refresh cookie. The API never refreshes sessions; the
  dashboard calls refresh after a 401 and retries once.
