#!/bin/sh
set -eu
psql -v ON_ERROR_STOP=1 -U postgres --dbname scheduler -v pw="$RUNTIME_PASSWORD" <<'SQL'
CREATE ROLE scheduler_runtime LOGIN PASSWORD :'pw';
ALTER ROLE scheduler_runtime SET statement_timeout = '5s';
ALTER ROLE scheduler_runtime SET lock_timeout = '3s';
ALTER ROLE scheduler_runtime SET idle_in_transaction_session_timeout = '10s';
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SQL
