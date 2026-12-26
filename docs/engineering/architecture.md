# Architecture

Scheduler has one deployable Go process and a PostgreSQL database. The same origin serves the compiled React client. Execute has its own process, release cycle, schema and credentials. Browser state is disposable apart from unsaved form values.

```mermaid
flowchart LR
  UI[React calendar] --> HTTP[api.go + contract.go]
  HTTP --> Identity[identity.go]
  HTTP --> Chat[assistant.go + conversation.go]
  Chat --> Vault
  Chat --> Tasks
  Chat --> Providers
  Chat --> Core
  HTTP --> App[planning_service.go]
  HTTP --> Core[internal/schedule]
  HTTP --> Store[store.go]
  Store --> SQL[postgres.go + history.go]
  SQL --> PG[(PostgreSQL)]
  App --> Core
  App --> Providers[providers.go]
  App --> Vault[credentials.go]
  App --> Tasks[execute.go]
  Tasks --> Execute[Execute HTTPS]
  Providers --> OpenAI
```

Read the arrows as calls. The important compile-time boundary is `internal/schedule`. Its only imports are the Go standard library. It receives an explicit clock reading, intent, task snapshot, calendar and cancellation context. It cannot call a model, query a database or read a session. Explicit previews keep a separate draft. Ordinary OpenAI calendar edits use the validated batch path below.

Within the domain, `calendar.go` defines event, goal and task estimate records. `edit.go` handles manual writes and occurrence exceptions. `preferences.go` defines local windows. `recurrence.go` expands routines. `goals.go` and `tasks.go` translate remaining work into jobs. `interval.go`, `placement.go` and `validation.go` separate arithmetic, choices and approval. This is one package because all these rules share a calendar's value types.

The executable wires the HTTP, identity, AI, audit and storage modules. Their boundaries are files and conventions in the root Go package. The Provider interface has two implementations. HTTP clients are injectable for service failures. The concrete store selects PostgreSQL or a loopback development file. There is no generic repository per SQL table. See [ADR 001](../adr/001-boundaries.md).

## Revising intentions

Ordinary OpenAI chat enters `server.converse` before local parsing. The model returns a natural reply and desired entries through `submit_timetable`. It can read additional dates, request availability or fetch pending Execute tasks on demand. The server allows up to two contextual reads followed by one submission and at most one correction. Explicit Local mode and goal previews retain the separate planner.

Each desired entry has an occurrence ID (null for new events), title, start, end, nullable status and nullable link. Removal, unscheduling and directed changes to protected commitments use separate ID lists. The server resolves links against the current owner’s goals and the tasks retrieved for that turn. It holds the base revision itself. Only the union of supplied date ranges is editable.

`schedule.Revised` ignores unchanged entries, preserves omissions, detaches changed occurrences on a copy, then checks the final half-open intervals. A recurrence edit writes an exception and a detached occurrence. The model can correct elapsed and completed events. Protection requires explicit identification in directed_ids. The model interprets the instruction, so that list protects against accidental displacement but cannot prove the model understood a change. No external appointments are cancelled.

A conflict returns both intervals and the unchanged timetable to the model. `Overlap.Addressed` rejects a repair that only changed unrelated records. It compares affected identities and intervals without interpreting titles. This cannot verify semantic satisfaction. The user sees the model's own reply after commit, with the validated differences under Activity. A successful calendar mutation invalidates an outstanding preview constructed against the previous state. Failed submissions leave the original calendar and preview intact.

On success, `Calendar.Backup` captures the prior data. `api.go` saves the new calendar and conversation in one version-checked write. A concurrent edit wins over a stale tool response. Cancelled or failed writes cannot publish a successful response. For streaming clients, `api.go:streamResult` flushes the authoritative calendar snapshot before the transcript. `model.ts:calendarStream` reconciles interrupted delivery with a read. Pure discussion produces only a completion event. See `TestTimetableConversation` and `TestTimetableContract`.

## Invariants and evidence

|Invariant|Enforcement|Evidence|
|---|---|---|
|An item has one owner|Session-derived principal, owner/item composite key, owner-scoped queries|TestIsolationAndApproval|
|Duration is positive|Item.Validate and calendar_items check|TestPostgres, TestRandomScheduleInvariants|
|A plan does not establish completion. Past outcomes are correctable.|Revised uses explicit status, preserves protection and checks the resulting intervals. Reopening or marking missed clears actual minutes. Undo restores the previous record.|TestPastOutcomeCorrection, TestLateNightReplan|
|Timetable rows respect ownership, revision, dates and conflicts|parseTimetable and Revised|TestTimetableContract, TestPopulatedBooking|
|Local plans respect configured placement limits|Available windows and independent Apply pass|TestRandomScheduleInvariants|
|No stale or partial local writes|Row version comparison and transaction|TestConcurrentReplayAndIsolation, TestFailedCommitAndCancellation|
|Remote identity stays stable|Edit checks existing Task, Execute scopes by grant owner|TestSiblingHandlers|
|A provider key belongs to one account and service|Authenticated encryption with associated data|TestCredentials, TestKeyVersionAndTamper|

The trust boundary ends at Execute and OpenAI. A successful local write cannot guarantee a remote task has not changed since the last response. A provider request may be billed even if no preview is saved.
