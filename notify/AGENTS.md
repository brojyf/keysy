# AGENTS.md

`notify` reads email requests from `public.outbox` and sends them through
Resend. It has no HTTP server.

Required environment variables are `NOTIFY_DATABASE_URL` and `RESEND_API_KEY`.
`NOTIFY_DATABASE_URL` uses the `keysy_notify` role, which has only SELECT, UPDATE,
and DELETE on `public.outbox` and bypasses RLS. Use the session pooler or a direct
connection (port 5432). Never read or write any other table.
`OTEL_EXPORTER_OTLP_ENDPOINT` is optional; when it is set, traces, metrics, and
logs go to `../otel`. Each attempt gets one span.

`notify` claims one row at a time. The claim adds 1 to `attempts` and sets
`next_attempt_at`, so a row is tried again if `notify` stops before it finishes.
After a failed claim, `notify` waits 30 seconds. Supavisor blocks an IP address
for 2 minutes after 10 failed logins in 150 seconds, and `api` uses the same
address.
Keep `deliveryTimeout` shorter than the first retry delay (30 seconds).

- Sent: `notify` deletes the row.
- Network errors, 5xx, 429 `rate_limit_exceeded` and `daily_quota_exceeded`, and 409
  `concurrent_idempotent_requests`: `notify` tries again after 30 seconds, 2, 8, and
  32 minutes, and then every hour.
- Other errors, invalid payloads, and rows not sent 24 hours after `created_at`:
  `notify` sets `failed_at` and `failure_reason`. These rows are the dead-letter
  queue. Nothing deletes them automatically.

HTTP failures are stored as `http_<status>_<name>`, for example
`http_401_validation_error`. If there is no name, the reason is `http_<status>`.

The 24-hour limit matches the life of a Resend idempotency key, which is the
`event_id`, so an automatic retry does not send a second email.

To replay a failed row, set `failed_at` and `failure_reason` to null, `attempts` to
0, and `created_at` and `next_attempt_at` to the current time. If the reason is
`network` or starts with `http_5`, or is `expired` with more than one attempt,
Resend may have sent the email already.

Grafana alerts match the log lines "notify email failed", "notify email delayed",
and "notify outbox failed". The notify down alert needs the
`go_goroutine_count` metric. Never log email addresses or Resend error messages.

Run `gofmt -l .`, `go vet ./...`, `bash ../.github/scripts/test-notify-postgres.sh`,
and `go build ./...`. Tests must not call live services.
