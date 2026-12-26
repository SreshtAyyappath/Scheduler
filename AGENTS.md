# Scheduler project instructions

## Priority

Keep the conversational calendar working. Read PROGRESS.md before continuing a refactor and update it after each meaningful milestone. Preserve private data, existing local changes and a recoverable source checkpoint. Never commit credentials, calendar stores, generated logs or backups.

## Calendar changes

- Ordinary OpenAI chat uses the current user's context and one native timetable submission when possible. Allow bounded reads or corrections. Keep local parsing, preview and goal planning separate. Do not run the offline optimizer over the model's timetable.
- Send ordinary OpenAI messages directly to the model before any local shortcuts. Never derive required titles or times from chat text on the server. Let the model choose timing and trade-offs. Preserve existing IDs, metadata, revision history and explicit protections. Elapsed plans do not establish completion. Allow corrections to past and completed events. Ignore omissions. Only explicit delete or unschedule operations remove an occurrence. Never infer permission to cancel an external booking or complete an Execute task from a calendar edit.
- Resolve IDs from the authenticated snapshot. Validate the response schema, affected dates, revision, timestamps, actual overlaps and repair consistency. Reject a failed batch as a whole. Return specific repair feedback without publishing partial changes.
- Save the calendar, transcript, undo state and revision atomically. Emit committed state before the final assistant message. Keep normal edits reversible without routine approval.
- Keep the calendar primary, the assistant conversational and the blackboard palette intact.

## Verification

Run `source ./env.sh`, `go vet ./...`, `go test -count=1 ./...`, `npm run build` and `npm run dom`. Run the race detector for concurrency or persistence changes. Use `npm test` for Playwright and `./scripts/test-postgres.sh` for a disposable PostgreSQL cluster when the environment allows. Verify persisted and rendered state independently. Identify simulated provider and browser tests explicitly. Use live credentials only with explicit bounded authorization and synthetic calendar data.
