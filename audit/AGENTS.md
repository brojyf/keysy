# AGENTS.md

`audit` consumes audit events from Kafka, stores them in Postgres, and serves
`/health`. It also serves `GET /v0/orgs/{orgId}/events` to the API. The request must send `AUDIT_INTERNAL_KEY` in `X-Internal-Key`, or `audit` returns 401. `/health` needs no key. The service needs SELECT on `audit_events`.
Each message may carry a top-level `target` string (who or what the action was done to). A missing or null `target` is stored as NULL; an empty or non-string `target` makes the message invalid. The `q` filter matches `actor_email` and `target`.

Required environment variables are `KAFKA_BROKERS`, `AUDIT_KAFKA_USERNAME`,
`AUDIT_KAFKA_PASSWORD`, `KAFKA_CA_FILE`, `AUDIT_DATABASE_URL`, and `AUDIT_INTERNAL_KEY`.
`PORT`, `HOST`, and `OTEL_EXPORTER_OTLP_ENDPOINT` are optional. An empty `HOST` listens on all interfaces; Fly sets loopback in `deploy/s6/audit/run`.

The service retries database errors forever and commits offsets after processing.
`org_deleted` deletes the org's audit rows and records it in `deleted_orgs`.
Later events for that org are skipped. The service needs DELETE on `audit_events`
and SELECT and INSERT on `deleted_orgs`.
It drops malformed messages and commits their offsets. The "audit event dropped"
log line is what the Grafana alert matches. Never log email addresses.

Run `gofmt -l .`, `go vet ./...`, `go test -race ./...`, and `go build ./...`.
The store integration test requires `AUDIT_TEST_DATABASE_URL` and applied goose
migrations. Other tests must not call live services.
