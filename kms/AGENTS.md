# AGENTS.md

`kms` holds the KEK (key encryption key) for secret values. It does two
operations for `api`: wrap and unwrap a DEK (data encryption key). It
never sees secret values, it never stores anything, and it has no database
access. Status: `internal/kek` seals (wraps) and opens (unwraps) DEKs, and
`internal/deks` serves `POST /v0/wrap` and `POST /v0/unwrap`.
`kms` now runs under s6 on the `keysy` machine at 127.0.0.1:8083. `api` calls
`POST /v0/wrap` when it saves secrets. Later, `kms` moves to a second Fly account.

## Why it is separate

`api` can read `value_ciphertext` and `wrapped_dek` from the database. If `api`
also held the KEK, one breach of `api` would expose every secret offline. With
`kms` separate, the party that has the database has no KEK, and the party that
has the KEK has no database. This is true only after the move to the second
Fly account.

## Deployment

On the `keysy` machine (first):

- Run `kms` under s6 and listen only on 127.0.0.1.
- The KEK is a Fly secret of the `keysy` app. `api` shares the machine, the
  user, and the environment, so a breach of `api` exposes the KEK.

In the second Fly account (target):

- Run `kms` as its own Fly app. Store the KEK only as a Fly secret of that app.
  Never give `kms` database or Supabase credentials.
- Use a separate deploy credential for the second account. The main
  repository's Fly token must not be able to deploy `kms`.
- Fly private networks do not connect across accounts, so `api` calls `kms`
  over the public network with TLS.

Always keep an offline backup of the KEK outside Fly. Without the KEK, no
secret can be decrypted.

## Move to the second Fly account

The move also rotates the KEK, because `api` could read the old one. KEK
rotation, rewrap, and the move are planned in issue #404.

## Interface

- HTTP JSON with Go and Gin.
- Every request except `/health` sends `KMS_INTERNAL_KEY` in `X-Internal-Key`,
  or `kms` returns 401.
- Wrap and unwrap are batch operations: one request carries many items, and the
  response keeps the request order. `api` sends one request per user request,
  never one request per secret.
- Each item carries its AAD. `api` builds it as `org_id + "/" + secret id`.
- `api` generates every DEK with `crypto/rand`. `kms` never generates a DEK.
- `POST /v0/wrap` takes `{"items":[{"dek","aad"}]}` and returns
  `{"items":[{"wrapped_dek"}]}`. Any invalid item fails the whole request with
  400, because only a bug in `api` can send one.
- `POST /v0/unwrap` takes `{"items":[{"wrapped_dek","aad"}]}` and returns
  `{"items":[{"dek"} or {"error":{"code":"OPEN_FAILED"}}]}`. A malformed
  request fails as a whole; an item that does not open fails alone, and the
  other items still succeed. The response never says why an item failed.
- Values are standard base64. Limits are constants in `internal/deks`.
  `MaxItems` must be at least `MaxChanges` in `api/internal/secret`, or large
  saves fail.
- Review each endpoint's design with the user before you implement it.

## Cryptography

- AES-256-GCM through Go's `cipher.NewGCMWithRandomNonce`: a random 12-byte
  nonce goes in front of the ciphertext and a 16-byte tag goes after it.
  A wrapped DEK is 60 bytes.
- Wrap and unwrap use `KEK`. There is no key ID column.

## Logging and limits

- Log every unwrap request (item count, result, request ID) so that misuse by a
  breached `api` is visible.
- Rate-limit unwrap by DEK count, not by request count. Limit the item count
  per batch and the request body size.
- Never log a KEK, a DEK, a wrapped DEK, or an AAD.
- Logs go to stdout as JSON and, when `OTEL_EXPORTER_OTLP_ENDPOINT` is set, to
  the OpenTelemetry Collector over OTLP/HTTP as service `keysy-kms`, with traces
  and metrics. Spans carry only the method, route, status, and request ID. On
  SIGTERM, `kms` stops HTTP within 6 s and sends buffered telemetry within 9 s,
  before s6 stops the collector.

## Environment

Required: `KEK`, `KMS_INTERNAL_KEY`. Optional: `HOST`
(empty = all interfaces; s6 sets `127.0.0.1`), `PORT` (default `8083`), and
`OTEL_EXPORTER_OTLP_ENDPOINT` (unset = no export).

`KEK` is standard base64 of 32 random bytes. Generate one
with `openssl rand -base64 32` and keep the printed text as the offline backup.
`kms` refuses to start when `KEK` is missing, is not base64, or is not 32
bytes.

## Checks

Run `gofmt -l .`, `go vet ./...`, `go test -race ./...`, and `go build ./...`.
Tests must not call live services.
