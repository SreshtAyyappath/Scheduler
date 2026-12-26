#!/bin/sh
# Restore into an unused database only. Never truncate the active calendar.
set -eu
test -f "$1"
target="scheduler_restore_$(date -u +%Y%m%d%H%M%S)"
docker compose exec -T db createdb -U postgres -O scheduler "$target"
docker compose exec -T db pg_restore -U scheduler --no-owner --exit-on-error --single-transaction -d "$target" < "$1"
echo "Restored into $target. Verify before switching DATABASE_URL."
