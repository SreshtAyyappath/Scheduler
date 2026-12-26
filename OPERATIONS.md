# Operations

For upgrades read [the migration and recovery checklist](docs/engineering/deployment.md) first. Migration 002 requires stopping old writers. Fresh installations create separate scheduler and scheduler_runtime roles. Existing volumes need a new RUNTIME_PASSWORD value and the role created once via `docker compose exec -T db /docker-entrypoint-initdb.d/runtime.sh` after recreating the db container with the new environment. Keep all original database and master secrets.

## Standalone deployment

Use an ARM64 or AMD64 Linux host with Docker Engine and a recent Compose plugin. Check available CPU, memory, disk, transfer allowance and pricing before provisioning. Keep PostgreSQL and application ports private. Allow public TCP 80/443, optionally UDP 443, and restrict administrative access. Point the DNS hostname at the host. Build from the Scheduler directory.

```sh
test -f .env || ./scripts/configure.sh
# Edit DOMAIN in .env. Use a bare hostname, without https:// or a path.
# Set EXECUTE_ORIGIN only if needed, e.g. https://tasks.example.org
docker compose -f compose.yaml -f compose.prod.yaml config --quiet
docker compose -f compose.yaml -f compose.prod.yaml up -d --build --wait
docker compose -f compose.yaml -f compose.prod.yaml exec -T app /app/scheduler invite
```

Caddy obtains HTTPS certificates. Compose overrides ORIGIN, removes the local published service port, and keeps database and certificate volumes persistent. Health probes use /health, PostgreSQL readiness and the Caddy admin endpoint inside the container. Confirm sign-in and logout, secure cookies and backups before inviting anyone. Never put API keys in frontend variables. Do not enable request-body or authorization-header logging.

### Shared edge with Execute

Use different hostnames and one public Caddy. For example, run both **base** Compose stacks and a host Caddy. Use the same Compose project name and database volume as the existing Execute deployment. Do not run either public production overlay in this layout. Set Scheduler ORIGIN=https://calendar.example.org and EXECUTE_ORIGIN=https://tasks.example.org. Set Execute's backend origin with this separate overlay saved in Execute as compose.edge.yaml.

```yaml
services:
  api:
    environment:
      ORIGIN: https://tasks.example.org
```

```sh
cd ../Execute
docker compose -f compose.yaml -f compose.edge.yaml up -d --build --wait
cd ../Scheduler
docker compose up -d --build --wait
docker compose exec -T app /app/scheduler invite
```

Use this host Caddy configuration. It forwards requests only to the two loopback listeners. Execute keeps its internal static web service.

```caddy
calendar.example.org {
    reverse_proxy 127.0.0.1:8787
}
tasks.example.org {
    reverse_proxy 127.0.0.1:8088
}
```

Keep independent environment files, database roles, migrations, backups and volumes. Cookies are host-only. Ensure Scheduler can resolve and reach the Execute HTTPS hostname from its container. If moving from an existing edge, preserve that edge's certificate storage and back up first. Rebuild the updated Execute stack before connecting. Its existing migration runner applies 003_scheduler.sql. Test updates independently and monitor memory on small instances.

## Backups and recovery

Run `./scripts/backup.sh` from Scheduler. It creates an owner-private custom-format dump in backups/ using the running db service. Schedule it with a host timer, retain multiple generations, encrypt before export and copy off-server. For example, with an existing age recipient and SSH backup host:

```sh
dump=$(./scripts/backup.sh)
age -r "$BACKUP_RECIPIENT" -o "$dump.age" "$dump"
scp "$dump.age" backup-host:calendar/
```

Store the age recovery identity and all master key versions in a separate protected password manager or secret vault. Keep them off the backup server. The database includes personal calendar data and encrypted provider credentials. Loss of the master key requires relinking credentials. Preserve Execute's own backups separately using its scripts. Never commit .env or backup archives.

Restore into a fresh database with `./scripts/restore.sh backups/FILE.dump`. It creates a uniquely named database in the same cluster without overwriting the primary. For off-server backups first decrypt with age to a restricted temporary file. Validate user counts, events and migrations, and provide the corresponding master keys. In a maintenance window, stop app, set the database name in both compose.yaml DATABASE_URL values to the verified target, and recreate app with the original Compose files. Update backup scripts to target that database. Keep the original database until verification is complete. Test restoration before relying on backups. After restoring old state, invalidate old sessions and invitations and review any resurrected grants before publishing.

## Key rotation

Each protected value is AES-256-GCM with a fresh nonce and authenticated owner, service and key version. Never replace MASTER_KEY_1 in place. Back up the database and secrets. During a maintenance window add MASTER_KEY_2 with a new 32-byte hex secret from `openssl rand -hex 32`. Keep the previous environment variable, set KEY_VERSION=2, and use the same Compose files as the deployment.

```sh
docker compose -f compose.yaml -f compose.prod.yaml stop app
docker compose -f compose.yaml -f compose.prod.yaml run --rm --no-deps app rotate
docker compose -f compose.yaml -f compose.prod.yaml up -d --force-recreate app
```

Rotation commits per user. Retry with both keys available after interruption. Verify a test account and take a fresh backup before removing old runtime keys. Retain old keys separately as long as backups need them. For a suspected compromise, revoke provider and Execute credentials as well.

## iPhone

Open the HTTPS invitation in Safari, create the account and navigate to the root address. Tap Share, choose Add to Home Screen, select Open as Web App if offered, and tap Add. Launch from the icon and sign in again if needed. The app supports safe-area padding, a mobile week agenda, tap-to-edit and standalone mode. Only public shell assets are cached. API and authentication responses bypass the service worker. Keep unsaved forms open during connectivity problems and check the saved state before retrying a timed-out operation. No physical iPhone or native build is required to run the web app.
