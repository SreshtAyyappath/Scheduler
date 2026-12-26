#!/bin/sh
set -eu
umask 077
mkdir -p backups
f=backups/scheduler-$(date -u +%Y%m%dT%H%M%SZ).dump
docker compose exec -T db pg_dump -U scheduler -Fc --no-owner scheduler > "$f.tmp"
mv "$f.tmp" "$f"
echo "$f"
