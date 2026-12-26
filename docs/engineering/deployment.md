# Releasing and recovering

Use [the operations runbook](../../OPERATIONS.md) for exact commands. The deployment units are the static bundle and Go service in one non-root Alpine image, a one-shot migration service using the same build, PostgreSQL with a named volume and optional Caddy. Build stages use the build host's Node and Go toolchains. Go cross-compiles without CGO. The image matrix still requires actual container tests.

## Upgrade checklist

1. Record the currently deployed image identifier, migration names, database version and master key versions. Back up Scheduler and Execute independently. Verify restore in isolation before touching production.
2. Review migrations for mixed-writer compatibility. Migration 002 changes where current items live. Stop v1 writers, including administrative rotation commands. A rolling mixed-version deployment is unsafe.
3. Ensure the runtime role exists. Fresh volumes receive it through scripts/runtime-role.sh. Existing installations must add RUNTIME_PASSWORD to .env, recreate the database container without deleting the volume, and run the mounted role script once if the role does not already exist. Migration grants are in scripts/grants.sql.
4. Run the one-shot migrate service using the schema owner. Start the runtime only on success. Check /live, /ready, login, calendar reads and a throwaway account's undo. Check Execute separately. Monitor the rate of stale_revision and integration failures.
5. Keep the old image and tested backups until the observation window passes.

If only the binary changed and schema is compatible, pin the previous image and restart it. If a migration changed the representation, stop new writes, restore the previous dump into a fresh database and switch both DATABASE_URL values and backup targets together. Preserve the failed database for reconciliation. Any post-backup changes need an explicit recovery decision. There is no automatic down migration.

## Recovery evidence

scripts/test-postgres.sh is designed to create a separate Docker network, run PostgreSQL tests, execute the synthetic query-plan investigation, dump a populated test database, restore it to another database and compare sorted content digests. It checks users, migrations, credentials, calendars, items and revisions. A digest check is not an operational sign-in drill. Conduct a separate encrypted backup restore with the original master versions. No live restore ran in this sandbox. Define a recovery point and recovery time target from the operator's backup frequency and actual restore timings.
