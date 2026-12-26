# Verification map

Run from Scheduler. Use the sibling Execute checkout only for the explicit cross-project checks. No command below contacts a paid AI endpoint.

```sh
. ./env.sh
go vet ./...
EXECUTE_CONTRACT=1 go test -race -count=1 ./...
go test -run '^$' -fuzz FuzzSubtract -fuzztime=4s -parallel=2 ./internal/schedule
go test -v -run 'TestIntentEvaluation|TestPromptBoundary'
npm run build
npm run dom
(cd ../Execute/backend && go test ./...)
./scripts/test-postgres.sh
npx playwright install chromium
npm test
```

|Test|What would falsify the invariant|
|---|---|
|TestRandomScheduleInvariants|Two plans differ on identical inputs, a protected ID changes, or a new block overlaps any occurrence. Fixed seeds generate 300 calendars across three zones|
|FuzzSubtract|For any minute in a 64-minute universe, a busy minute is free, or a free minute occurs other than once. The reference is a bitmap|
|TestEndpointsAndLeapDay, TestSeriesEditAndUndo|A midnight event vanishes, touching endpoints overlap, or an exception changes the original series after undo|
|TestConcurrentReplayAndIsolation|Sixteen independent writers both win, repeated requests create extra revisions, or two users collide on a replay key|
|TestPostgres|Two connections disagree after a commit, an injected constraint failure persists the version bump, or a concurrent writer bypasses the revision gate|
|TestRemoteAmbiguity|A simulated remote commit with a lost reply causes a second PATCH|
|TestSiblingHandlers|Real Execute handlers reject Scheduler's grant or serialize an incompatible task. Only the SQL driver is simulated|
|TestContract|The Go structs, OpenAPI document and generated client declarations drift|
|TestBridge|The production frontend and Go handlers disagree on create, overlapping lanes, view changes, approval, undo, credential linking or mobile task scheduling|

The DOM bridge communicates over pipes and uses temporary storage. It bypasses real browser layout, Service Worker behavior and the OS network. The Playwright suite starts a disposable loopback process, captures day, week and month at two sizes and exercises taps. Open every artifact after a successful run. Check density, label wrapping, overlap clipping, touch target sizes, current-time alignment and contrast. Browser emulation is distinct from a physical iPhone.

## API changes

Edit the Go structs and operations registry. Run `UPDATE_CONTRACT=1 go test -run TestContract`, review openapi.json and contract.generated.ts and rebuild the UI. The generator covers response models and field names. Domain validation remains stronger than generated structural schemas. Adding required fields is a breaking change for cached clients. Prefer additive fields and coordinate service worker upgrades.

## Status of the local verification

Offline tests, the race run, a 224,094-execution interval fuzz run, TypeScript and the production build passed. The host denied Docker and socket access. PostgreSQL, EXPLAIN, the restore comparison, browser launch, screenshots and real network paths must be checked elsewhere. CI is configured to exercise these on a Docker-enabled runner. A standalone checkout skips sibling-specific tests unless that checkout is added. There is no claim that CI has run.

## Conversational goal regression checks

Run `go test -run 'TestMixedGoalPreview|TestModelSuggestions|TestRoutineConflict|TestWeekBoundaryWithAppointment'`. These cover question gating, stale revision rejection, undo, strict nested JSON, an invented deadline, pending Execute work, adjustments without another model call, and conflicting routines. The model test uses an in-process fake transport.

Run `npm run build && npm run dom` to drive the production bundle through the Go handler bridge at 1366 and 390 pixels. The test edits a calendar item, closes and resumes it, then cancels with Escape. It checks zero confirmation calls and the destructive button class. It also creates, revises, removes and approves goal suggestions. jsdom cannot validate colour, typography or touch geometry. Run `npm test` with Chromium available to capture goal and preview screenshots alongside the calendar views.
