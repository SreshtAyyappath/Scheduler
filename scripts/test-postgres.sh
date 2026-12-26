#!/bin/sh
# Requires Docker. Create an isolated, short-lived cluster without a host port.
set -eu
cd "$(dirname "$0")/.."
network=scheduler-test-$(openssl rand -hex 6)
pw=$(openssl rand -hex 32)
docker network create --internal "$network" >/dev/null
cleanup() {
  docker rm -fv "$network" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
docker run -d --name "$network" --network "$network" --network-alias testdb -e POSTGRES_PASSWORD="$pw" postgres:17-alpine >/dev/null
for n in $(seq 1 60); do
  if docker exec "$network" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then break; fi
  sleep 1
done
for name in scheduler_test execute_test; do docker exec "$network" createdb -U postgres "$name"; done
# Build tests outside the internal network, then run against only this cluster.
tmpdir=$(mktemp -d)
export CGO_ENABLED=0
go test -c -o "$tmpdir/scheduler.test"
if test -f ../Execute/backend/go.mod; then (cd ../Execute/backend && go test -c -o "$tmpdir/execute.test"); fi
docker cp "$tmpdir/scheduler.test" "$network:/tmp/scheduler.test"
if test -e "$tmpdir/execute.test"; then docker cp "$tmpdir/execute.test" "$network:/tmp/execute.test"; fi
rm -f "$tmpdir/scheduler.test" "$tmpdir/execute.test"
rmdir "$tmpdir"
docker exec -e SCHEDULER_TEST_URL="postgres://postgres:$pw@127.0.0.1/scheduler_test?sslmode=disable" "$network" /tmp/scheduler.test -test.v -test.run '^TestPostgres$'
if test -f ../Execute/backend/go.mod; then docker exec -e EXECUTE_TEST_URL="postgres://postgres:$pw@127.0.0.1/execute_test?sslmode=disable" "$network" /tmp/execute.test -test.v; fi
docker exec -i "$network" psql -U postgres -d scheduler_test -v ON_ERROR_STOP=1 < scripts/plans.sql
docker exec -e SCHEDULER_TEST_URL="postgres://postgres:$pw@127.0.0.1/scheduler_test?sslmode=disable" "$network" /tmp/scheduler.test -test.run '^$' -test.bench BenchmarkPostgresRead -test.benchmem
docker exec "$network" pg_dump -U postgres -Fc scheduler_test -f /tmp/roundtrip.dump
docker exec "$network" createdb -U postgres restored_test
docker exec "$network" pg_restore -U postgres -d restored_test --exit-on-error --single-transaction /tmp/roundtrip.dump
for database in scheduler_test restored_test; do
  digest=$(docker exec "$network" psql -U postgres -d "$database" -At -v ON_ERROR_STOP=1 -c "
  SELECT count(*),md5(string_agg(value,'|' ORDER BY value)) FROM (
    SELECT to_jsonb(t)::text AS value FROM calendar_items t
    UNION ALL SELECT to_jsonb(t)::text FROM calendars t
    UNION ALL SELECT to_jsonb(t)::text FROM revisions t
    UNION ALL SELECT to_jsonb(t)::text FROM credentials t
    UNION ALL SELECT to_jsonb(t)::text FROM users t
    UNION ALL SELECT to_jsonb(t)::text FROM migrations t
  ) content")
  if test "$database" = scheduler_test; then original="$digest"; else test "$digest" = "$original"; fi
done
echo "Restored calendar, item, user, credential and revision data matched."
