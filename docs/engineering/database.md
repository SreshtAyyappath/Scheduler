# PostgreSQL and data ownership

Read migrations in filename order. `001.sql` creates users, hashed session and invitation lookup tables, calendars, credentials and revisions. `002_items.sql` extracts existing Data.Items into individual rows with ordinality. The former JSON array is removed. Stop older writers during this migration. A v1 process would otherwise repopulate the obsolete array. Back up first.

The transaction in `store.go:migrate` obtains a PostgreSQL advisory transaction lock, then conditionally inserts a migration name. If any DDL fails the transaction rolls back, including that migration marker. The lock coordinates migration processes only. Calendar writes rely on row locks.

## Reading one calendar

`postgres.go:readCalendar` joins the owner row with encrypted credentials and aggregates only that owner's items in ordinal order. One statement gets a consistent snapshot at READ COMMITTED. Zero rows in the child table produce an empty JSON array. The API never serializes the credential object. Calendar metadata retains preferences, current proposal, one undo image, model and usage.

|Index|Reason|
|---|---|
|calendar_items(owner,item_id)|Stable per-owner identity, owner prefix for the correlated aggregate and upsert|
|one_task_estimate|Only one estimate per Execute ID per owner, while allowing multiple event blocks|
|sessions(hash), invitations(hash)|Equality lookup of a high entropy secret's digest|
|sessions_owner, session_expiry, invitations_expiry|Account cascade and bounded expiry cleanup|
|revisions(owner,version)|Append order and history lookup|
|request_once|Unique owner-scoped replay keys, excluding requests without keys|

Times are integer epoch milliseconds in the payload with generated bigint columns for constraints. The original IANA zone remains with each recurrence. Each kind shares a typed Go record. Goals and task metadata are independent rows. A flexible JSON payload keeps optional fields extensible. The database enforces kind, temporal order, priority, palette bounds and identity. Go enforces richer rules. No speculative index on timestamps exists while the app reads the entire personal calendar.

## Writing

`savePostgres` obtains the calendar revision first. `syncItems` materializes the input once, deletes absent IDs, and upserts only distinct payloads or ordinals. Credentials change only for credential updates and rotation. All dependent changes and the receipt commit together. This avoids per-item round trips, but still sends O(N) data for an edit. Revisions store data snapshots for calendar-changing actions and JSON null for metadata-only actions. There is no replay dependency for reads.

The pool is capped at twelve open and four idle connections. Normal request queries have five-second context deadlines. The Compose runtime role also has a three-second lock deadline. The runtime can insert audit rows and read only the columns needed for duplicate detection. Database owners can still modify history. Use owner-scoped administrative deletion and verify backup retention separately.

## Query investigation

Run `./scripts/test-postgres.sh` on a Docker host. `scripts/plans.sql` creates 100 synthetic owners with 500 items each inside a transaction, analyzes statistics and executes EXPLAIN (ANALYZE, BUFFERS) for the correlated read and conditional update. The final rollback discards the workload. Compare estimated rows with the actual 500 children, look at sort memory, heap fetches and shared buffers. A sequential scan on a tiny parent can be cheaper than an index scan. Capture the actual plan before changing indexes. No real query plan was collected in the development sandbox.
