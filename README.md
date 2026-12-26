# Scheduler

[Engineering learning guide](docs/engineering/learning-guide.md) · [Architecture](docs/engineering/architecture.md) · [HTTP API](openapi.json) · [Review and release gates](docs/engineering/review.md)

A personal calendar with per-user planning, invitation-only accounts and an optional Execute connection. The repository lives alongside Execute. Each project builds and runs independently.

## Start here

For the existing checkout, run from this directory on Linux with Go 1.27, Node 24, npm and OpenSSL.

```sh
./scripts/local.sh
```

Open the invitation printed by the process. Create a username and a password of at least 12 characters. Use http://localhost:8787 on subsequent visits. If a link expires or you need another account, stop the service and run `./scripts/local.sh invite`. The local script chooses the installed Node 24.22.1 for that process only when present.

This is a single-process development mode. It uses an ignored, private .local-calendar.json file and the first master key in .env. It has its own users and data. Keep it on loopback and never run multiple writers or a second invite process while it runs. The PostgreSQL deployment below is the intended long-term store. There is no automatic transfer from file mode.

### PostgreSQL development

Use a recent Docker Compose with !reset support. The setup script generates independent random secrets in a mode 0600 .env file. Keep that file private.

```sh
test -f .env || ./scripts/configure.sh
docker compose up -d --build --wait
docker compose exec -T app /app/scheduler invite
```

Stop file mode before starting Compose on the same port. Visit the single-use link within 24 hours. Repeat the last command for each new user. Invitations use a URL fragment. Treat the entire link as a secret. Only shell administrators can generate invitations. Use `docker compose down` to stop without deleting the database volume.

For development against your own empty PostgreSQL database, set DATABASE_URL and MASTER_KEY_1 in the environment. Run `npm ci && npm run build && go build -o scheduler .`, then `./scheduler invite` and `./scheduler`. Use SSL for remote database connections. The dedicated Compose migration service or standalone server applies embedded numbered migrations inside a transaction, protected by an advisory lock. The same migrations can be run explicitly with `./scheduler migrate` as a schema owner. For Compose use `docker compose run --rm migrate`. The runtime role cannot change the schema. Back up before upgrading.

## A morning workflow

1. Set your timezone and daytime hours in Settings. Add categories and save preferences. Add events with a title and time. Open Advanced settings → Protect from automatic changes for an important commitment. You can still direct the assistant to change it using conversation context. In Local planning, the daily meal setting reserves time even without a visible block. Working hours apply to activities marked **Working hours only**. Study and other focus blocks count toward the focus budget.
2. Open **Goals** and describe one or more outcomes. Try “I want to exercise five times a week and read more.” Choose **Plan now** for immediate application or **Preview plan** for review. Review the suggested effort and first steps, adjust or remove individual suggestions and inspect the calendar before accepting. **Add manually** works without a key. **Advanced settings** contains scheduling windows, priority, splitting, recurrence and colours. Weekly frequency means the number of sessions of the stated duration per week. Enter meetings by tapping the grid or choosing New event. Drag blocks to move, or drag the bottom edge to resize. On touch, hold for 300 ms first. The date and time fields are also available by keyboard. Edit a repeating series or just one date. An all-day event uses an exclusive end date.
3. Choose a date and submit **Plan my day**. Local mode supports a small command set including **Plan my week**, **Plan tomorrow**, **Plan my remaining tasks tomorrow**, **Make today lighter**, and **Schedule 45 minutes of reading**. Other text can produce an ordinary day plan. Local mode is a deterministic parser. Choose OpenAI for natural-language interpretation.
4. Close an editor with × or Escape. Resume edit keeps the latest unfinished item in memory until a calendar revision changes or the page reloads. Unsaved settings and credentials are discarded on close.
5. In OpenAI mode the assistant can correct past and present plans and rearrange future entries, including ones previously marked fixed. “Team sync was cancelled” removes that occurrence from Scheduler. It never cancels a booking, contacts invitees or marks an Execute task complete. The calendar composer applies feasible requests immediately. Try **I want to watch Doomsday at 5 PM**, **Actually, skip gym today**, **Move reading to tomorrow**, or **Undo that**. Use the sparkle button for the assistant panel, personal memory and history. Say **preview** for a draft. OpenAI assistant turns can use one model call for ordinary turns and up to four with lookups and a correction, plus bounded transient retries.
6. Dashed blocks show the pending proposal. Select one to adjust its start, or open Preview to see explanations, removals and warnings. Accept or discard explicitly. Undo restores the previous calendar revision after an edit or acceptance. Refresh after another tab makes changes. A saved preview blocks manual edits until resolved.
5. Record completion, skipping and actual minutes in an event. The sidebar summarizes the selected day. Completing a block never completes an Execute task. Use **Complete task** and confirm to affect Execute.

### AI credentials

Each user opens Settings → AI configuration, chooses a model with native function calling and structured JSON support, and saves their own OpenAI API key. Model and key replacement use the same form. Test connection makes a potentially billable request without calendar contents. Remove clears the saved credential. The composer lets you switch to Local. There is no server-wide provider key. OPENAI_MODEL sets the initial model for newly registered accounts. MAX_TOKENS controls the completion limit from 128 to 4096, default 3200 for chat. The initial calendar context is capped at 96 KB for chat and 24 KB for previews. The backend permits ten planning or test attempts per account per minute, uses a 16-second request timeout and retries transient provider failures at most twice. Expand Technical details for sanitized provider diagnostics. The per-user counter records reported API tokens from planning and connection tests even when subsequent scheduling fails. Consult the provider for billing.

The model receives titles, windows, relevant events, task titles on demand, bounded goal and pending activity descriptions, goal metadata, settings and your request. Chat includes event occurrence IDs, goal references and up to 14 days of activity history. Event descriptions, passwords and credentials are excluded. Keep secrets out of messages, titles, goals and pending activities. Assistant turns can include recent exchanges and relevant saved memory notes. Titles are labeled as untrusted. The provider can propose multiple goals, routines and activities over a one-to-seven-day horizon. It can ask optional follow-up questions. Answering or skipping in OpenAI mode makes another provider request. Adjusting individual suggestions runs the scheduler locally on the server. For multi-goal requests consider MAX_TOKENS=4096 if the provider reports a truncated response. The [OpenAI structured outputs guide](https://developers.openai.com/api/docs/guides/structured-outputs) describes the schema format. No other paid provider is enabled.

### Execute

Update the sibling Execute backend, its migrations and frontend together. Set EXECUTE_ORIGIN to the public HTTPS origin with no path or trailing slash and restart Scheduler. In file mode a local Execute at http://localhost:8088 also works. Inside a container localhost refers to that container. Use a reachable HTTPS hostname for Compose.

Sign in to Execute in a separate tab and follow the token link from Scheduler settings to /scheduler.html. Create a token, paste it once into Scheduler and connect. The token expires in 90 days. Issuing another revokes the previous grant. Disconnect erases the Scheduler copy. Revoke the token on Execute too, especially after a suspected leak. The token permits listing tasks and conditional completion only. No Execute password is shared.

- The browser uses Execute's own session and CSRF check to POST or DELETE /api/scheduler/token. Execute stores the token digest. Scheduler sends its user's encrypted-at-rest grant as bearer authorization only to the configured origin. Redirects are disabled.
- GET /api/scheduler/tasks uses the real Execute task representation, including string IDs and updated_at timestamps. PATCH /api/scheduler/tasks/{id}/complete requires X-Task-Updated and checks ownership. Retrying a completed task preserves its completion timestamp. Reopening a task or renaming it makes a stale timestamp fail.
- Refresh runs on connection, focus, calendar changes, completion and manual request. Blocks reference external IDs. Estimates, windows, priority, deadline and splitting live in Scheduler. Drag from the desktop drawer or use Schedule. The planner deducts completed or future blocks from the estimate. Existing blocks survive external deletion and disconnect.
- There is no distributed transaction. Acceptance rechecks the task snapshot. A change after this check may still race. Refresh after ambiguous failures before retrying. A linked outage can block planning. Manual calendar changes remain available. A missing task can also mean that a different Execute account was linked. Keep the same Execute installation and account to preserve ID meaning.

## Implementation

The Go HTTP service serves the React, TypeScript, Vite and Motion application and owns authentication, storage, planning, provider and integration code. PostgreSQL uses database/sql and the cached lib/pq driver. Each account has one versioned calendar. PostgreSQL stores each event, goal and external task estimate in an owner-scoped row, including epoch-millisecond timestamps, IANA zones and recurrence exceptions. A separate calendar header stores preferences, categories, undo and draft state. Revision snapshots preserve changes. Users, session digests, invitations and encrypted credentials have separate tables. All writes use ownership and optimistic version checks. The snapshot design favors personal workloads. Calendar history grows with each write, and a larger deployment should benchmark and normalize it.

FullCalendar was considered for its mature time grid and touch support. It was unavailable in the offline dependency cache. A custom React grid uses Luxon, interval lanes, pointer events and native task dragging. This enables the chalk palette, exact preview rendering and compact mobile agenda. Trade-offs include maintaining overlap, gesture and DST behavior. Only daily, weekday and weekly series are supported. Use the editor for recurring moves and cross-day changes. Week columns share a time axis, so DST weeks can misalign wall-hour labels. Overnight waking or work windows are unsupported. The planner uses five-minute candidate slots and greedy priority/deadline ranking. It cannot guarantee an optimal packing. It leaves recurring blocks in place. Undo and redo are one step each. There is no public signup, password recovery, background synchronization or offline editing queue.

### Verification

```sh
. ./env.sh
npm run build
go vet ./...
go test -v ./...
EXECUTE_CONTRACT=1 go test -count=1 -run TestSiblingHandlers
npm run dom
(cd ../Execute/backend && go test ./...)
./scripts/test-postgres.sh
npx playwright install chromium
npm test
```

The contract test starts the sibling Go HTTP mux over pipes with a database/sql fixture. DOM tests run the production bundle against real Scheduler handlers, a temporary file store and a mock task transport. The PostgreSQL script creates a disposable internal Docker network and cluster for both repositories' database tests. Run on a host matching the Go build architecture. The browser suite runs a private loopback server and temporary users and produces six images in screenshots/. Mobile emulation is a Chromium viewport with touch enabled. Review the screenshots and test physical iOS separately. No tests require a paid AI key.

See [Operations](OPERATIONS.md) for TLS, backups, rotation, and iPhone installation.
