# From constraints to a schedule

This page describes the optional heuristic used for local plans and previews. For direct calendar changes see [Revising intentions](architecture.md#revising-intentions).

Start with `internal/schedule/Plan` in planner.go. The function receives absolute milliseconds. It converts date boundaries in the user's IANA zone and advances dates with AddDate. The interval type is half-open. A meeting ending at 10:00 does not overlap a class starting at 10:00. A five-minute buffer makes that arrangement infeasible for a new placement.

## Example

Assume availability from 09:00 to 12:00. Two fixed meetings cover 09:30–10:00 and 09:55–10:30. With a five-minute buffer their union is 09:25–10:35. Subtracting that union yields 25 and 85 minutes. A 90-minute unsplittable activity cannot fit. If splitting is allowed with a 20-minute minimum and a 60-minute target, 25 plus 65 can work only if the placement policy uses both gaps. The greedy policy can pick 60 first and strand 30 minutes. On failure it releases all tentative pieces and reports the activity. This example is a useful reason to distinguish heuristic failure from a proof of impossibility.

## Control flow

1. Expand relevant recurring commitments and reserve fixed, completed, ongoing and protected items. Keep original flexible slots reserved until their own turn. Goal accounting uses existing linked sessions per day or configured week. Task estimates deduct future or completed blocks. Elapsed unfinished task blocks do not consume the estimate.
2. Sort by descending priority, ascending deadline with missing deadlines last, then stable ID. Generated IDs use the selected date plus a counter and skip existing IDs. Identical input ordering and clock yield identical results.
3. In `available`, intersect waking hours with any work and activity bounds. Reject dates after a deadline. Remove past time, the configured meal and merged reservations expanded by buffers. Flexible neighbors use the larger of buffer and break. Count focused minutes intersecting the civil day. The light intent halves the cap.
4. `sessionSize` enforces the minimum, remaining budget and split permission. In each gap, try its first and last possible grid starts and the nearest grid point to the preference. The grid has five-minute spacing. Sessions may have an arbitrary integer minute duration.
5. Minimize the cost in `penalty`. Start with absolute preference distance, add 180 per later day and half the already scheduled flexible minutes, then subtract twice the candidate duration. Add ten for each unusably short edge gap and nearby category switch. A related task or goal within twenty minutes earns a fifteen-minute credit. Equal costs choose the earlier start. These are tunable heuristics, not learned weights.
6. `Calendar.Apply` independently checks protected IDs, duplicates, actual duration, horizon, deadline, overlap, meals, focus limits and buffers. Manual preview edits preserve the proposed duration. Existing manual overlaps are allowed. A failed placement retains its prior reservation and returns a machine-readable Unscheduled record and a human warning.

## Cost and limitations

Let N be stored records, B expanded reservations, J jobs, D days, P session attempts including failed pieces, and T tasks. Task accounting is O(N+T). Goals use an index of their sessions and a bounded date loop. Sorting jobs costs O(J log J). Each session attempt can sort B reservations per day and score O(B) gaps, scanning neighbors for each. Worst case is O(PD(B log B + B²)), plus copying existing reservations for moves. Carry-over checks can cost O(N²). The independent approval pass scans items for each change and expands nearby recurrences. The benchmark isolates Plan. It excludes validation, JSON and storage.

The horizon is at most seven days, at most 1,000 jobs. Very dense overlap, repeated one-minute tasks and many long series deserve separate stress tests. A per-day reservation index would help dense schedules. An interval tree adds little when almost every operation needs all gaps. Consider bounded backtracking if the two-gap counterexample causes real user complaints. See [ADR 002](../adr/002-placement.md).

## Proposing new records

`internal/schedule/ideas.go` copies the items and category map before constructing the planning input. Without copying the map, a discarded colour suggestion could survive in preferences and undo history. A pending goal enters goalJobs, a one-off activity enters the job queue directly, and a proposed fixed event blocks placement. Routine proposals end within the preview horizon. A protected overlap or waking-hours conflict blocks the routine. Eligible flexible activities enter repair. The user can create longer recurring series manually.

A seven-day preview beginning Friday spans two calendar weeks. For a five-session goal the planner could previously allocate three sessions before Monday and four more afterward. goalJobs now caps new minutes across the preview at one weekly allowance while still deducting saved sessions in their own calendar week. The greedy assignment may miss a feasible later day. Unplaced sessions produce warnings. TestWeekBoundaryWithAppointment exercises this boundary.

At approval Calendar.Apply reconstructs the candidate records, checks fixed commitments again, then validates flexible placements. The API saves the resulting data and prior snapshot together under the existing version check. Unknown or stale proposal IDs never select an existing record to update.

## Adaptive repair

A request for a 17:00 movie used to reach commitmentIssue with Exercise still occupying 17:00. The preflight rejected the movie before job placement. Calendar.Apply repeated the same mistake by checking the anchor against original slots. Merely changing extraction or disabling the preflight would leave an unsafe commit path.

In `ideas.go:BuildPreview`, partition the owner's snapshot into protected reservations and eligible activities. A movable record must be an uncompleted, future, flexible, non-recurring timed event in the window. Linked tasks need an active task snapshot. A title protected by the user remains reserved. `commitmentIssue` checks the requested anchor against waking hours, the preview horizon, buffers and retained commitments. A recurring series is checked as a unit. If blocked, the request can be adjusted in preview. Autonomous execution leaves the saved schedule alone.

`repair.go:repairPlan` reserves the requested time and releases the directly affected activities together. Their records still count toward goals and Execute estimates, preventing duplicate jobs. Existing placements outside this set remain occupied. The first pass searches the entire permitted window for each displaced activity, subject to deadlines, minimum sessions, breaks, splitting, daily workload and the existing five-minute scoring rules. Stored preferences guide placement, with an original-time fallback. Goal sessions normally stay on their original local date. An explicit tomorrow instruction changes the eligible date.

If work is displaced without a slot, retry with one additional unlocked block at a time (at most eight), then allow a full repack. Compare candidates lexicographically by total priority of deferred existing blocks, unplaced job count, moved block count and total absolute shift in minutes. Ties keep the earlier candidate. A day with no feasible slot leaves a standalone displaced record in Data.Pending. Goal and task work remains represented by its source. Future planning considers pending records again. The heuristic can miss solutions requiring a different job order. It does not infer travel times from locations.

Complexity is at most ten placement passes using the cost above, plus linear scans for each anchor and O(NJ) identity lookups per comparison. Cancellation is checked during placement. Calendar.Apply detaches original slots before checking new commitments and replacements. It rejects protected moves even if an earlier stage erred. Automatic application and optional manual acceptance share this validation. The calendar version and Execute snapshot are checked again before the local write.

Run `go test -run 'TestAutonomousMovie|TestRepairRepackAndNoRoom|TestProtectedConflictAndEmpty|TestLateStart' -bench BenchmarkMovieRepair -benchmem`.
