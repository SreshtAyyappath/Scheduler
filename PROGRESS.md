# Scheduler refactor progress

## Milestone 1 · Checkpoint and direct timetable path

- Verified a private, 114-file source checkpoint at `../scheduler-checkpoint-Uz7Hg3IV/source.tar.gz` with tar comparison before editing. The repository had no commits. The archive excludes the live calendar, secrets and build output. Extract into a separate directory to compare. Never overwrite the working tree or restore personal data from it.
- Traced chat through `executeTurn`, `assist`, `converse`, `schedule.Revised`, the versioned save, and the calendar-first SSE response. The old validator reran placement and rejected moves outside a computed conflict chain. An earlier implementation accepted secondary edits without checking the requested booking.
- Added strict `submit_timetable` rows, reply, inclusive dates, revision, change flag, assumptions and issues. Unchanged rows and omissions retain existing data. New IDs come from the server. Explicit skip/defer operations remove one occurrence. Slot moves preserve duration and resize is explicit. Removed the mandatory placement search, scoring, inferred resize permission and focus/buffer rejection from chat. Offline planning and explicit previews keep the existing engine. The assistant renders the reply beside committed differences.
- Passed targeted Go tests for contextual edits, scoped tools, populated bookings, conflicting writes, false claims and Doomsday with simulated provider responses. The live Doomsday check used the configured BYOK account with an isolated file store, synthetic events, a two-request ceiling and 1200 completion tokens per request. Scheduler returned HTTP 502 on the first attempt. Socket creation returns EPERM and DNS fails here. No upstream answer was received. The temporary live test was removed. Never run paid checks automatically.
- Next steps in order. Add the seven-turn store readback test and negative schema/window cases. Run `source ./env.sh && go test -count=1 ./...`. Update project instructions and architecture docs. Build the client, run the DOM harness, race tests, Playwright and isolated PostgreSQL checks where possible. Record blockers and final commands here.

## Milestone 2 · Conversation and persistence tests

- `go test -run TestTimetable -v` passed. The scripted OpenAI transport completed the six conversational requests in six calls. Undo needed zero calls. The test reopens the isolated store after every turn and checks committed SSE events, timestamps, original metadata, omissions, completed history, read-only GRE advice and undo. These are application tests, not live language-quality measurements.
- The timetable contract test rejects stale revisions, malformed dates, missing/unknown fields, an inconsistent change flag, unknown IDs, out-of-window moves and unintended duration changes.
- Next run the complete Go suite, production build and DOM workflow. Reconcile the docs and instructions with the new protocol. Check browser and PostgreSQL availability. Docker daemon access was denied by the sandbox.

## Milestone 3 · Integrated build

- Passed `go vet ./...`, `go test -count=1 ./...`, `npm run build` and `npm run dom`. The React DOM bridge used real Go handlers and an isolated file store with simulated provider outputs. It withheld assistant completion and measured 6.4 ms at 1366 px and 4.0 ms at 390 px from event delivery to the DOM mutation. This does not measure browser paint or live provider latency.
- Next reconcile AGENTS.md, architecture notes and ADR 006. Finish race testing and run isolated browser/PostgreSQL commands. Verify the checkpoint and the final source changes without touching live data.

## Milestone 4 · Project guidance

- Added Scheduler/AGENTS.md and updated docs/engineering/architecture.md, docs/engineering/ai-engineering.md and docs/adr/006-assistant.md. Documented the direct conversation path, separate local mode, one-call target, correction limit, explicit removals, atomic save and post-commit event ordering.
- Next run race, Docker database tests and Playwright. Review the reduced code path and rerun the affected tests if it changes.

## Milestone 5 · Recovery and cleanup

- `go test -race -count=1 ./...` passed. `npm test` could not start Chromium (sandbox host shutdown returned EPERM). `./scripts/test-postgres.sh` failed before cluster creation because the Docker socket is inaccessible. No browser, PostgreSQL or live reasoning success is implied.
- Removed the duplicate assistant retry loop in the legacy preview path and its obsolete inspect command. Ordinary chat now has only the native bounded loop. Removed the redundant read-only check after the explicit preview routing decision. The complete non-race Go suite passed again.
- Compared the changed source files with the verified source archive. Remaining local work is the final verification pass after cleanup. Keep the external verification steps pending until the host allows sockets.

## Milestone 6 · Final integration coverage

- After the legacy cleanup, the complete Go race suite passed again. Both DOM widths passed, at 6.4 ms and 3.4 ms respectively for simulated commit-frame arrival to DOM mutation.
- The full seven-turn session now runs twice against the isolated file store, starting with both “I have a movie at 5 PM.” and “bro i have a movie at 5 pm”. Both passed. The same workflow is wired into TestPostgres/timetable with a separate read connection. It skipped locally because no isolated scheduler_test database is available.
- Next rebuild the stale local executable, rerun the suite after these fixture edits and record any final blockers. Do not restart the user's process or edit their live file.

## Milestone 7 · Local handoff

- Preserved the previous executable at `../scheduler-checkpoint-Uz7Hg3IV/scheduler.before-refactor`. Built the Go binary and replaced the stale executable by rename. No existing service was restarted. The working tree is uncommitted. User calendar files, sessions and keys were left in place.
- Final checks after the fixture edits passed with `go vet ./...`, `go test -count=1 ./...` and `go test -race -count=1 -run 'TestTimetable|TestConcurrentConversation|TestPopulatedBooking' ./...`. The earlier full race, client build and desktop/mobile DOM checks also passed. The file-store workflow used scripted OpenAI responses. Do not infer live quality from those results.

### Next session

1. Start in `the Scheduler project directory` and run `source ./env.sh`. Check availability with `docker info` and `getent hosts api.openai.com`. No further local refactor is required to run the new workflow.
2. On a socket-enabled host run `npm run build && npm test` and `./scripts/test-postgres.sh`. Inspect the calendar before assistant completion and after undo. Confirm the disposable PostgreSQL run includes the timetable conversation and restore check.
3. To use the rebuilt app, stop the old development process if running and run `./scripts/local.sh`. Select OpenAI in the composer. The file-backed local service listens at http://localhost:8787.
4. The live provider check remains blocked here. On an authorized network-enabled host, use an isolated test calendar and that account's own configured provider. Use synthetic Exercise at 17:00–17:45 on a future day. Bound usage to two outbound calls, 1200 completion tokens each, no paid retries beyond that. Send the Doomsday request and verify the saved event at 17:00, displaced Exercise, original duration and undo. Keep both requests and credentials out of logs. Do not run any test against the user's personal calendar.

### Diagnosis of rejected bookings
- Source and binary checkpoint in ../scheduler-checkpoint-Pq9xqHcq. Fresh build matched the installed pre-edit Go build ID. Process visibility and network sockets are restricted here.
- Saved turns 26 and 30 show native tool rejections. The server injected a regex-derived title and overwrote the final error. TestModelOwnsBookingTitle failed before changes for both historical phrasings with three scripted calls and one persisted event.
- Next remove that constraint and fallback from OpenAI chat, then verify disk and DOM and rebuild.

### Title and error handling
- Removed the injected title, regex confirmation filter and canned failure from converse. Structured responses cover advice and edits. Exhausted validation returns the actual issue with no write. The desktop and mobile DOM bridge passed with the observed phrasing and simulated responses.
- New regression now sees two persisted events in one call. Fix the row-order assumption, then move OpenAI dispatch above local shortcuts and preview handling. Recheck the full suite.

### Direct OpenAI dispatch
- executeTurn routes all ordinary OpenAI chat before shortcuts, preview questions and legacy interpretation. History tools use the existing undo/redo edits. Context uses the eight most recent memories without scanning message keywords. Local commands and the separate goal workflow remain available.
- The previous DOM fixture exceeded the shared ten-request limit when typed undo began using the provider. The DOM bridge now simulates a correct one-call timetable and a one-call undo, keeping production limits. TestPopulatedBooking retains the three-step repair case. DOM bridge passed at 1366 and 390. New tests for both historical turns, Doomsday and an open preview passed.
- Next run final vet, Go tests, race checks and rebuild. Chromium launch failed with EPERM and the sandbox policy rejected a request for an external connectivity check. No live verification yet.

### Verification checkpoint
- Passed go vet ./..., go test -count=1 ./..., focused race run (title, open preview, timetable, stale conversation, populated repair and conversational follow-ups), npm run build and npm run dom. Final simulated React render after commit frame took 6.1 ms desktop and 3.5 ms mobile. Scripted provider, actual handler and isolated development file store. No personal calendar writes.
- Rebuilt scheduler, verified missing old failure string and changed build ID (Ems1ANeqZmNuV6QGTFWd prefix). Running process unverified. Isolated server bind and Chromium failed with EPERM. Docker denied access for scripts/test-postgres.sh. No live calls were made.
- Next on a socket-enabled host restart via ./scripts/local.sh, compare go tool buildid scheduler with go tool buildid /proc/<server-pid>/exe, run npm test and ./scripts/test-postgres.sh, then follow the bounded synthetic live test above. Check casual chat and a follow-up in separate isolated turns within the authorized budget. Verify disk and screen before claiming live success.

### Calendar as a plan
- Checkpoint ../scheduler-checkpoint-ycQPRj0l. TestLateNightReplan reproduced HTTP 422 after three provider fixture calls with "Exercise is finished or underway. Leave it unchanged." Both the existing-event guard and new start >= current millisecond rejected valid revisions. Chat also appended assumptions, issues and change descriptions.
- Next remove clock-based edit restrictions, allow explicit status corrections and test overnight persistence, rendering and undo.

### Editable history and overnight changes
- Removed elapsed-time and completed-state rejections from Revised, removed assistantDay clamping from OpenAI, supplied explicit outcome corrections and a seven-day lookback. Model replies and internal activity now render separately.
- TestLateNightReplan checks 23:14:37 Asia/Kolkata, saved cross-midnight intervals, one revision and undo. Updated the date boundary test to use a date beyond the new lookback. Next verify the production DOM with a fixed test clock and both day views.

### Overnight verification
- Replaced the OpenAI availability tool’s preference-filtered free times with unoccupied intervals across two local dates. Confirmed no bedtime truncation in TestScopedAssistantTools. Explicit past outcome correction, repeating and removing an activity passed in TestPastOutcomeCorrection. User-facing chat shows Reply and keeps other information in Activity or technical details.
- Passed go vet ./..., go test -count=1 ./..., focused race tests, npm run build, npm run dom and NIGHT_REPLAN=1 npm run dom. Desktop and mobile simulations checked both dates, disk, undo and early stream rendering. Scripted provider only. Backend rebuilt with build ID prefix edexb0HwE9H_avDuUnt_.
- Outstanding live checks are blocked. DNS for api.openai.com failed, Chromium launch returned EPERM, Docker socket denied and localhost unreachable here. Next on a socket-enabled host run npm test and ./scripts/test-postgres.sh and restart via ./scripts/local.sh. Use a synthetic test account with authorized BYOK and the same message on a controlled late-night clock. Inspect both dates and undo with a bounded live request. No live credentials used or personal calendar edits made.

### Continuous timeline diagnosis
- Checkpoint ../scheduler-checkpoint-xPDMfOdz. Revision 34's model notes identify 23:25 local time. Exercise was saved at 23:10, sleep at 01:55–02:00, study mentioned without a corresponding addition. The previous revision and sleep-window errors were passed to the model during repair. No evidence that the renderer shifted those times.
- Day used one clipped column per date and reset scroll on date changes. Next implement a single rolling elapsed-time column, test a midnight crossing, then tighten the structured time contract and verify the late-night turn.

### Continuous Day timeline
- Day now expands one seven-date recurrence range into one elapsed-time column. Scroll changes the header date. A compensated rebase loads adjacent days from the existing owner snapshot. Explicit navigation refocuses while mutations leave scroll alone.
- Production DOM checks passed for normal and overnight turns at 1366 and 390, including rebase, one crossing element, duration, date header and undo. Next isolate old activity diagnostics from model context, validate the current minute and time offsets and test additional dates.

### Timing and horizon plus alpha baseline
- Offset-aware RFC3339 rows now distinguish now, corrections and ordinary placements. The model receives a request clock, local weekday and zone, and can read additional date pairs with stable occurrence IDs. Old tool notes and revision numbers are excluded from conversation context. Full Go tests passed.
- Before latency optimizations BenchmarkChatTurn on amd64 (i7-14650HX) took 388437, 379186 and 420514 ns/op for 150 iterations each, 7204 request bytes, one scripted provider call. Includes HTTP handler and isolated local file save, excludes real transport/provider latency.
- Next verify the Friday 23:26 case, bind factual confirmations to committed changes, instrument provider timing, audit and test deployment, document launch gates in ALPHA.md.

### Friday regression
- Full Go tests passed. TestFridayRepairAndTruthfulConfirmation rejects a backdated immediate start, returns the authoritative clock, commits one corrected timetable, retains the following appointment and drops a fabricated guitar-lesson claim. Calendar write confirmations are derived from the validated delta. Advice uses the model reply.
- Next measure real provider deltas when available, recheck the production UI with the 23:26 scenario, and validate deployability without publishing anything.

### Alpha checks and responsiveness
- Added per-stage request ID timings, streamed provider tool assembly and first-delta measurements. The client receives authoritative state after commit and shows pending input immediately. The fragmented-stream test checks credential/log isolation, usage accounting, recovery on interruption and a disk reopen.
- Passed full Go tests, full race run, go vet, go mod verify, formatting checks, production client build and both DOM commands. Rebuilt scheduler (SJZpH6c4QralH8M9H6Ub) and cross-compiled static arm64/amd64 binaries. Verified production Compose publishes only Caddy ports. No live deploy.
- Benchmark median after 456139 ns/op, 5496 payload bytes, one scripted call. Payload fell 24 percent while median handler time rose by 68 microseconds. Desktop/mobile overnight receipt-to-DOM was 11.4/7.9 ms. No live latency evidence. Docker, Chromium and DNS still blocked. Next finalize ALPHA.md with operational checks and launch gates.

### Private Alpha v0.1 candidate
- ALPHA.md contains P0/P1/P2 release gates, operational commands, measurements, recovery and feedback guidance. The deployment-only archive and SHA256SUMS are in ../scheduler-alpha-c0njTk3z. Verified checksum, fresh extraction, placeholder secret generation in isolation, production Compose configuration, frontend build with project-local dependencies and static Linux ARM64 build. Removed the disposable extraction. No real .env, calendar, backup, node_modules or test fixture is in the archive.
- Additional passes include node --test cache.test.mjs and EXECUTE_CONTRACT=1 go test -count=1 -run '^TestSiblingHandlers$' . (real sibling mux with fixture DB). Browser launch failed before tests with EPERM, Docker daemon denied access and api.openai.com could not resolve. No paid calls or cloud changes.
- Decision: hold invitations. On a connected staging host run npm test and scripts/test-postgres.sh from the full tree, deploy privately per ALPHA.md and test two synthetic accounts through HTTPS, real BYOK within an explicit cost cap, clock correctness, timeline, undo, reload, restart and isolated restore. Collect real latency and usage and check on a physical iPhone. Do not overwrite the existing local calendar or keys.

### Alpha blocker and midnight follow-up
- Source checkpoint ../scheduler-checkpoint-5WLjdR0p. Revision 34 has unprotected Exercise 23:10–23:55, Movie through 01:55, Sleep 01:55–02:00 and next-morning Gaming. The failed request was not persisted. Its exact provider arguments are unavailable.
- TestChangeOfMindDuringActivity failed before the change with 3 calls, HTTP 422. A valid correction reusing Gaming's existing ID hit pendingAddition before final validation. Next allow reuse, return the conflict pair for one repair, then test against the UI and disk. Midnight needs a dedicated row with a shared time/position conversion.

### Conflict repair
- Reproduced the failed ID-reuse path before the fix. TestChangeOfMindDuringActivity now passes on one corrected timetable and on a failed repair that leaves all original records unchanged. Existing movie scenarios pass. Overlap is still checked after applying every row on a copy. Feedback now carries both intervals, current snapshot and revision, with one final correction.
- Next reserve a dedicated date band and test continuous day pointer geometry and real handler persistence through the DOM harness.

### Midnight timeline
- Reserved a full-width 38px row per date. One elapsed-time projection drives the clock, day segments, scroll anchoring and pointer coordinates. The overnight drag test initially tried to grab a handle while the harness deliberately held the undo stream open. Releasing that frame before manual edits fixed the fixture.
- NIGHT_REPLAN and CHANGE_PLAN passed with the built React UI and Go handler at 1366 and 390px, including overnight ID continuity, persisted drag/resize, undo and clock checks around midnight. Provider simulated, development store. Next run release checks and verify what this environment permits.

### Alpha verification, Dec 26
- Confirmed a conflict after two lookups gets a single fourth call. Tested the updated regression in the ordinary Go suite. Full race suite passed (started before adding the two-lookup variant). Go vet, formatting, production build and all three DOM flows passed at both sizes. Overnight commit frame to DOM was 20.4 / 14.9 ms, excluding paint and provider time. Rebuilt local binary. Deployment-only archive ../scheduler-alpha-ioC2M9BU passed checksum, Compose configuration, frontend and linux/arm64 builds.
- Remaining launch checks require network and browser access. Chromium failed at sandbox_host_linux.cc:41 (shutdown EPERM), Docker API denied, sockets unavailable for live OpenAI. No paid call or modification to personal data. Next run npm test and ./scripts/test-postgres.sh in a permitted environment, then test the exact correction in a synthetic OpenAI account and inspect the midnight transition on desktop and phone. Restart ./scripts/local.sh before local retest.

### Dec 26 mutation blocker
- Checkpoint ../scheduler-checkpoint-ufPwsvuv. No raw provider arguments or request ID match in workspace or user journal. The old line 90 requires skip/defer with planned/done/skipped to produce that message. TestSaturdayGames reproduced HTTP 422 after three calls with skip + skipped. Next split the strict schema by operation and verify persisted state.

### Operation-specific calendar edits
- Create, update, delete and unschedule now have separate strict tool shapes. Ordinary moves carry just ID and times. Status is optional and absent from removals. New entries inherit NewItem's flexible default. Existing flags survive. No new scheduling decisions in the backend.
- Saturday games test reopened the development store and verified move/delete in one simulated model response, malformed delete with status corrected in two, one revision, retained metadata and undo. SATURDAY_GAMES=1 npm run dom passed at 1366 and 390 with the real React client and Go handlers. Next run full checks, rebuild and verify with live provider when permitted.

### Mutation release checks
- Full Go tests and race detector, vet, formatting, production build and all four DOM modes passed. Rebuilt ./scheduler and checked the checksum, Compose config, frontend and ARM64 build of ../scheduler-alpha-oERnIAt0. No personal data modified.
- Remaining verification requires networking. Socket creation denied, Chromium sandbox shutdown EPERM, Docker API denied. On a permitted host run npm test and ./scripts/test-postgres.sh. Start ./scripts/local.sh, check OpenAI accepts the new tool schema and repeat the Saturday request against an isolated synthetic account, inspecting persisted times and undo. No live provider calls performed here.

### Desired timetable, Dec 26
- Checkpoint ../scheduler-checkpoint-knJLBVO0 contains the prior source and binary. One strict event shape replaces the 24 edit variants. Server owns revisions, loaded intervals, IDs and diffing. Natural replies wait for the existing save and calendar-first stream. Execute lookup is on demand. History uses a token estimate, and memory ranks relevant notes with recency as a tie breaker.
- Removing title matching reproduced the unrelated-edit failure in TestPopulatedBooking. A repair now checks the actual changed IDs and disputed interval. Full Go suite passed afterward. The overnight DOM test matched the user's own text before the response. Changed the wait to match the model's full reply. Next rerun and extend coverage for preview, Execute and history.
- Attempted one live gpt-4.1-mini call through the real provider client with synthetic Saturday plans and the configured account's BYOK, limited to two attempts and 1200 tokens each. DNS failed before connection (1.90ms, zero reported usage, revision 0). No paid response or live reasoning measurement available.

### Focused refactor verification
- Built local scheduler and dist. Increased generated MAX_TOKENS in .env and .env.example from 800 to 3200 without changing credentials. Updated existing architecture and alpha notes. New deployment archive ../scheduler-alpha-ZZ2YGrOl passed checksum, production Compose configuration and extracted frontend/Linux ARM64 and AMD64 builds.
- Passed Go tests, race detector, vet, module checks, formatting and all four React/Go DOM flows with an isolated file store and scripted provider at 1366 and 390px. Confirmed the natural reply after commit, missed workout follow-up after undo, direct protected edit via context, Execute fetch only on demand, long messages, stale conflict handling and save failure withholding calendar and reply. All remaining verification gates are external to this environment.
- BenchmarkChatTurn, three runs of 200 turns, median 0.736 to 0.680 ms with one simulated call. Payload 11,377 to 5,484 bytes. ALPHA.md records the separate component samples. No hosted latency numbers.
- Remaining blockers before sharing: PostgreSQL skipped without isolated DSN and Docker API denied. Playwright Chromium launch failed at sandbox_host_linux.cc:41 EPERM. Live provider attempt failed DNS. Next run ./scripts/test-postgres.sh and npm test on a permitted host, then retry a bounded synthetic OpenAI turn on a disposable calendar. Verify actual reply, ID, overlap, revision, undo, mobile and timing before inviting users. Use ./scripts/local.sh to start the rebuilt development application. No deployment performed.

### Gaming interval investigation
- Checkpoint ../scheduler-checkpoint-bJ3MO6SR. The regression covers two unprotected activities. No matching historical provider arguments found. The interval error requires a parsed end at or before the start.
- Before the fix, TestGamingIntervalRepair reproduced HTTP 422 on two invalid submissions. Old-end and equal-time tests failed because the tool error omitted both timestamps, event ID, duration and a corrected end. Original arguments did reach the repair request. Next improve the prompt and return actionable timing feedback, then check the application, persisted data and live provider.

### Gaming duration feedback
- Adopted autonomous conflict resolution instructions, explicit duration_minutes in calendar context and end-field guidance. Validation still rejects nonpositive durations. Repair feedback now includes timestamps, a corrected end based on the original interval when moving, and guidance to include all affected entries. No automatic invalid write or extra provider step.
- TestGamingIntervalRepair passes for equal and inverted times in Asia/Kolkata and a second invalid result. Tests reopen the isolated store. Attempted a bounded synthetic request with the configured gpt-4.1-mini BYOK. One 6,288-byte initial payload, 1.58 ms to DNS failure, no upstream HTTP response, no tokens reported, revision 0. sandbox_approval=false prevented network-enabled retry. Next run the real handler and React harness with an invalid first submission, check full suite and rebuild.

### Gaming regression verification
- Go suite, targeted race tests, vet, frontend build and four React DOM scenarios passed at 1366 and 390 px with simulated provider and file persistence. Saturday games verified repair, calendar-first publication, undo and missed exercise. Rebuilt scheduler. No user calendar edits.
- Live verification remains open. On a network-enabled host repeat the isolated Kolkata request with configured OpenAI (one submission plus at most one repair), inspect timestamps in memory and verify the saved revision and visible events. Run npm test and ./scripts/test-postgres.sh there. Chromium sandbox startup failed with EPERM and Docker access was denied here.

### Latest intention first
- Updated conversation.go system and conflict feedback to place the latest request first, reorganize displaced plans and silently recheck the actual result. No backend scheduling rules added. Checkpoint ../intent-ZDWZ9OtM.
- TestLatestRequestReplacesPreviousSlot verifies two saved turns and one conflict repair using simulated provider output. Full Go suite, vet, build and React DOM harness passed. Rebuilt scheduler.
- Next verify live time placement and follow-up changes against an isolated calendar when api.openai.com resolves. DNS still unavailable here. Simulations validate message delivery and saved state only.
