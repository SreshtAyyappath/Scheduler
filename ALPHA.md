# Scheduler · Private Alpha v0.1

**Release decision — hold invitations.** The local candidate is ready for owner testing. Live AI quality, PostgreSQL recovery and an HTTPS browser run still require a connected staging host. No public service was deployed.

## What works locally

- Invite-only accounts, password login, logout, per-account history, preferences, memory and encrypted OpenAI credentials. Each person pays for their own provider use.
- Calendar editing, recurrence exceptions, Day, Week and Month views. Day scrolls through midnight and expands a rolling seven-date range from the loaded calendar. Overnight entries retain one identity. Today and date arrows explicitly reposition the view.
- OpenAI chat receives the current request clock, time zone, selected date, adjacent dates, recent turns, preferences, goals and pending activities. It can request more dates and linked Execute tasks. New plans use the request minute. Intentional corrections can change elapsed or completed entries. Marking missed or reopening clears recorded minutes. Undo restores the previous calendar state.
- An ordinary change uses one structured model response. The server checks identities, time offsets, intervals, overlaps and revision before one atomic save. It publishes the calendar before chat completion. The model’s own reply follows the commit. Activity lists actual differences. Calendar changes close outdated previews.
- Local commands work without a key. They have a smaller vocabulary and separate planning rules. Execute linking is optional. Leave EXECUTE_ORIGIN empty unless a trusted installation is available.

## Launch audit

| Priority | Risk and decision |
|---|---|
| P0 · data and access | Invitation reuse, account isolation, incorrect credentials, key tampering, stale writes and failure before commit have automated coverage. Confirm these with the production runtime role, TLS cookies and a restored PostgreSQL copy before storing anyone else's data. A missing recovery key makes stored credentials unusable. |
| P0 · schedule integrity | The recorded backdated start and false study confirmation were reproducible failure modes. The model can correct historical plans and supplies its own reply. Check semantic accuracy against Activity and the actual timetable. Incomplete provider streams cannot mutate the calendar. Verify the real provider path before inviting users. |
| P1 · daily usability | The rolling timeline, overnight display, missed activities, follow-ups and undo passed simulated tests. A real browser, iPhone, network interruption and live model quality remain launch checks. Verify the clock, sleep interval and following morning rather than judging the reply alone. |
| P1 · operational performance | Measure hosted provider and database latency, resource use, backup size and restore time. A small host is a starting point. No provider price or free-tier entitlement was assumed. |
| P2 · deferred | Broader visual polish, additional model providers, extended undo UI, offline mutation sync and native packaging. |

## Local owner test

From the Scheduler directory, stop the previous local server first.

```sh
source ./env.sh
./scripts/local.sh
```

Open http://localhost:8787. The first run outputs an invitation. With an existing store, use the existing login or start with `./scripts/local.sh invite` to issue an additional invitation. Do not run two file-mode writers. Preserve the existing .env and .local-calendar.json together for local recovery. The server binds loopback. **Do not expose file mode to the internet.** A new PostgreSQL deployment starts empty. These steps do not import the development account or calendar.

In Settings → AI Configuration choose OpenAI, enter your own key and model, then save. Testing the connection and sending chats can incur charges. Choose OpenAI in the composer. The Local selection does not use the model. The development default is gpt-4.1-mini. MAX_TOKENS limits output per call. New configurations allow 3,200 completion tokens. Longer replies can increase cost. An ordinary turn allows three model steps including reads. A rejected timetable gets one final correction, up to four steps total, with bounded transient transport retries. The cap is not a monetary budget.

## Deployment on one Linux host

Use ARM64 or AMD64 Linux with Docker Engine and a Compose plugin supporting !reset. Use a private staging hostname first. Restrict SSH, allow inbound TCP 80/443 and optionally UDP 443, and point DNS at the host. Only Caddy should publish ports. Use [the shared edge instructions](OPERATIONS.md#shared-edge-with-execute) if another proxy already owns them. Keep the two services' databases, credentials and backups separate.

1. Use the deployment-only archive in a fresh private directory, or transfer the source excluding .env, .local*, node_modules, dist, binaries, .git and backups. Verify the archive checksum before unpacking. There is no published release image.
2. Generate secrets once on the host. Edit DOMAIN to a bare hostname. Keep MASTER_KEY_1 and every subsequent version in an independent recovery vault. Never regenerate keys when upgrading.
3. Run the following from that directory. The migration job uses the schema owner, the app uses scheduler_runtime and the schedulerdb volume persists across restarts. Caddy handles HTTPS. The runtime container runs without root privileges.

```sh
test -f .env || ./scripts/configure.sh
chmod 600 .env
# Set DOMAIN in .env before continuing.
docker compose -f compose.yaml -f compose.prod.yaml config --quiet
docker compose -f compose.yaml -f compose.prod.yaml up -d --build --wait
docker compose -f compose.yaml -f compose.prod.yaml ps
docker compose -f compose.yaml -f compose.prod.yaml logs --tail=50 app migrate
# Replace the example with the staging hostname.
curl --fail https://calendar.example.org/ready
docker compose -f compose.yaml -f compose.prod.yaml exec -T app /app/scheduler invite
```

Use the first invitation for the owner. Each link expires after 24 hours and can be used once. Deliver privately. Never share logs containing invitation output. Verify HTTPS, Secure/HttpOnly cookies, login after logout and refusal of a reused invitation. On iPhone open the HTTPS root in Safari and use Share → Add to Home Screen.

**Back up before upgrades and daily.** Schedule `./scripts/backup.sh` from this directory on the host. Encrypt and copy dumps off-server. Keep keys separate. Run `./scripts/restore.sh backups/FILE.dump` to restore into a new database. Inspect users, item counts, revisions and credential decryption in isolation. Invalidate old sessions and invitations before switching over. Do not run Compose down with -v on a live installation. Follow [backup, restore and key rotation](OPERATIONS.md) and [migration and rollback](docs/engineering/deployment.md). Never run mixed writers across incompatible migrations.

## Checks before invitations

```sh
source ./env.sh
go vet ./...
go test -race -count=1 ./...
npm run build
npm run dom
NIGHT_REPLAN=1 npm run dom
CHANGE_PLAN=1 npm run dom
SATURDAY_GAMES=1 npm run dom
npm test
./scripts/test-postgres.sh
```

Run these from the full working tree with project dependencies installed. The deployment archive omits test fixtures and development tools. The last two commands require working Chromium and Docker respectively. The PostgreSQL harness creates disposable databases and compares a restored dump. It does not replace a restore drill of the deployed runtime. Test the actual deployment with two isolated throwaway users and synthetic data. Verify one cannot see the other's conversations, events or AI settings. Refresh after saving, restart the app, reopen the same conversation and undo. Check both calendar dates and the restored records.

For the paid smoke test use a dedicated owner-controlled OpenAI project with a spending limit, one synthetic account and a bounded request budget. Do not use family calendars. At Friday 23:26 local time, or with a controlled staging clock, include an elapsed workout and a Saturday appointment. Ask for exercise, a two-hour movie, study and sleep starting at 02:00. Check that the plan starts at the correct minute, the movie is one continuous event, sleep extends to a reasonable wake time and the Saturday commitment survives. Check the committed revision and both dates before and after reload. Test a missed activity and an undo. Record requests, usage and elapsed time. Stop at the agreed budget. Do not loop on failures.

## Verification evidence and speed

The build environment passed Go tests and race detection, vet, module verification, formatting, the production frontend build, the Execute sibling handler contract with a fixture database, and DOM tests at 1366 and 390 pixels. Static Linux binaries cross-compiled for ARM64 and AMD64. Compose configuration resolved with just the proxy ports exposed. Container execution, PostgreSQL, real browsers, physical iPhone and live OpenAI were unavailable.

The measurements below use a scripted provider and an isolated on-disk development store on an Intel i7-14650HX. They do not represent hosted latency.

| Measurement | Result |
|---|---|
| Overnight handler, median of 3 runs × 200 turns | 0.736 ms before and 0.680 ms after the timetable refactor. One scripted provider call per turn. |
| Provider payload and median allocations | 11,377 → 5,484 bytes and 1,020 → 1,003 allocations |
| Calendar frame to React DOM mutation | 18.5 / 14.7 ms for desktop / mobile. Overnight 22.4 / 14.8 ms. Browser paint excluded. |
| Fragmented stream, one successful fixture request | 17 µs calendar load, 53 µs context and prompt, 164 µs simulated provider including 88 µs to first delta and 16 µs generation, 61 µs validation, 92 µs file save, 28 µs publication, 476 µs total. 113 fixture tokens. |

Reproduce with `go test -run '^$' -bench '^BenchmarkChatTurn$' -benchtime=200x -count=3 .` and `go test -v -run TestStreamedChatAndRecovery .`. The handler benchmark resets fixture state outside the timed section. The provider fixture makes no paid calls.

Use request_id in JSON logs to correlate receipt, load, prompt construction, provider attempts, first streamed function delta, generation, usage, validation, commit and publication. Count provider request records for retries and assistant provider steps for successful calls. Browser Performance measures include assistant.turn, calendar.delivery and calendar.nextFrame. Delivery estimates assume synchronized clocks. Provider tool deltas stay private until validated. Users see immediate pending feedback and a committed timetable before completion. The first provider delta is not user-visible prose. Live time to first meaningful reply, paid usage and bottlenecks are unmeasured.

## Troubleshooting and feedback

- **Wrong calendar or old build** — check the hostname, signed-in account, time zone, visible date and model selection. Restart the intended service and reload. The local file and hosted database are separate.
- **No change or interrupted request** — refresh once and inspect the saved timeline and Activity before retrying. A newer revision prevents a stale save. A provider timeout can still count toward billing.
- **AI unavailable** — inspect the sanitized error in Technical details. Check model access, quota or billing before retrying. Local calendar editing remains available.
- **Service unavailable** — check /live, /ready, migration logs and disk space. Preserve the volume and original master keys.
- **Feedback** — privately send the operator the request ID, local date/time and zone, browser/device, selected view, sanitized reproduction steps, expected result, actual result and whether it survived reload. Redact names and private events. Never send API keys, passwords, session cookies, invitation links, raw prompts with personal details or database dumps. For suspected cross-account access stop inviting users and restrict access immediately.
