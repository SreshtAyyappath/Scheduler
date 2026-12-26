#!/bin/sh
set -eu
psql -v ON_ERROR_STOP=1 -U postgres --dbname scheduler -v pw="$DB_PASSWORD" <<'SQL'
CREATE ROLE scheduler LOGIN PASSWORD :'pw';
ALTER DATABASE scheduler OWNER TO scheduler;
ALTER SCHEMA public OWNER TO scheduler;
SQL
