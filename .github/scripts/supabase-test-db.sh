#!/usr/bin/env bash

IMAGE="supabase/postgres:17.11.0.017"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CONTAINER="keysy-test-db-$$"

psql_in_container() {
  local role="$1"
  shift
  docker exec -i -e PGOPTIONS "$CONTAINER" \
    psql -U "$role" -d postgres -v ON_ERROR_STOP=1 -q "$@"
}

start_test_db() {
  docker run -d --rm --name "$CONTAINER" -e POSTGRES_PASSWORD=postgres "$@" "$IMAGE" >/dev/null
  trap 'docker rm -f "$CONTAINER" >/dev/null 2>&1 || true' EXIT

  for _ in $(seq 1 60); do
    if psql_in_container supabase_admin -c 'select 1' >/dev/null 2>&1; then
      sleep 3
      psql_in_container supabase_admin -c 'select 1' >/dev/null 2>&1 && break
    fi
    sleep 1
  done
  psql_in_container supabase_admin -c 'select 1' >/dev/null

  for migration in "$ROOT"/supabase/migrations/*.sql; do
    echo "migrate $(basename "$migration")"
    if grep -q 'auth\.sessions' "$migration"; then
      PGOPTIONS='-c check_function_bodies=off' psql_in_container postgres -o /dev/null <"$migration"
    else
      psql_in_container postgres -o /dev/null <"$migration"
    fi
  done
  psql_in_container supabase_admin -o /dev/null <"$ROOT/supabase/tests/stubs/auth_sessions.sql"
}
