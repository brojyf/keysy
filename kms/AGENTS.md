# AGENTS.md

`kms` holds the KEK (key encryption key) for secret values. It does three
operations for `api`: wrap, unwrap, and rewrap a DEK (data encryption key). It
never sees secret values, it never stores anything, and it has no database
access. Status: `internal/kek` seals (wraps) and opens (unwraps) DEKs, and
`/health` is the only endpoint; the wrap, unwrap, and rewrap endpoints come
next. Until `kms` is deployed, `api` wraps and unwraps DEKs in process. Then
`kms` runs on the `keysy` machine, and later it moves to a second Fly account.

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
  Never give `kms` database, Kafka, or Supabase credentials.
- Use a separate deploy credential for the second account. The main
  repository's Fly token must not be able to deploy `kms`.
- Fly private networks do not connect across accounts, so `api` calls `kms`
  over the public network with TLS.

Always keep an offline backup of the KEK outside Fly. Without the KEK, no
secret can be decrypted.

## Move to the second Fly account

The move also rotates the KEK, because `api` could read the old one.

1. Deploy `kms` in the second account with `KEK` = a new KEK and
   `KEK_PREVIOUS` = the current KEK.
2. Point `api` at the new `kms`, remove `kms` from the `keysy` machine, and
   unset the KEK on the `keysy` app.
3. Do steps 3 to 5 of KEK rotation.

## Interface

- HTTP JSON with Go and Gin.
- Every request except `/health` sends `KMS_INTERNAL_KEY` in `X-Internal-Key`,
  or `kms` returns 401.
- Wrap and unwrap are batch operations: one request carries many items, and the
  response keeps the request order. `api` sends one request per user request,
  never one request per secret.
- Each item carries its AAD. `api` builds it as `org_id + "/" + secret id`.
- `api` generates every DEK with `crypto/rand`. `kms` never generates a DEK.
- An item that fails returns its own error. The other items still succeed.
- Review each endpoint's design with the user before you implement it.

## Cryptography

- AES-256-GCM through Go's `cipher.NewGCMWithRandomNonce`: a random 12-byte
  nonce goes in front of the ciphertext and a 16-byte tag goes after it.
  A wrapped DEK is 60 bytes.
- Wrap always uses `KEK`. Unwrap tries `KEK`, then `KEK_PREVIOUS` if it is set.
  There is no key ID column.
- Rewrap returns "current" if `KEK` opens the DEK. If only `KEK_PREVIOUS`
  opens it, rewrap seals it with `KEK`. The DEK never leaves `kms`.

## KEK rotation

Safe with many machines. `value_ciphertext` does not change.

1. Set `KEK` = old, `KEK_PREVIOUS` = new. Wait until every machine runs it.
2. Set `KEK` = new, `KEK_PREVIOUS` = old. Wait until every machine runs it.
3. Then wait longer than the `api` request timeout (10 s), so that writes that
   got a DEK wrapped with the old KEK finish.
4. Run `api`'s `cmd/rewrap`. It rewraps every row still on the old KEK and
   writes back only if `wrapped_dek` is unchanged. Run it again: it must report
   0 rewrapped and 0 failed.
5. Remove `KEK_PREVIOUS`. Destroy the offline copy of the old KEK only after
   every database backup older than step 4 expires.

## Logging and limits

- Log every unwrap request (item count, result, request ID) so that misuse by a
  breached `api` is visible.
- Rate-limit unwrap by DEK count, not by request count. Limit the item count
  per batch and the request body size.
- Never log a KEK, a DEK, a wrapped DEK, or an AAD.

## Environment

Required: `KEK`, `KMS_INTERNAL_KEY`. Optional: `KEK_PREVIOUS`, `HOST`
(empty = all interfaces; s6 sets `127.0.0.1`), and `PORT` (default `8083`).

`KEK` and `KEK_PREVIOUS` are standard base64 of 32 random bytes. Generate one
with `openssl rand -base64 32` and keep the printed text as the offline backup.
`kms` refuses to start when `KEK` is missing, is not base64, or is not 32
bytes.

## Checks

Run `gofmt -l .`, `go vet ./...`, `go test -race ./...`, and `go build ./...`.
Tests must not call live services.
