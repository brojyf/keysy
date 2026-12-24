#!/usr/bin/env bash
set -euo pipefail

source "$(dirname "$0")/supabase-test-db.sh"
PORT=54330
start_test_db -p "127.0.0.1:$PORT:5432"

cd "$ROOT/notify"
KEYSY_TEST_DATABASE_URL="postgres://supabase_admin:postgres@127.0.0.1:$PORT/postgres?sslmode=disable" \
  go test -race -cover "$@" ./...
