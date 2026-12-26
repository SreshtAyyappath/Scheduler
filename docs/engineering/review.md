# Engineering review and backlog

This is a source review backed by isolated tests. The checks in testing.md distinguish runnable evidence from release gates.

|Perspective|Weakness found|Change made|
|---|---|---|
|Backend|Every database call shared one mutex, and domain placement depended on random ID creation|Limit the mutex to file mode. Move deterministic planning into internal/schedule with injectable time and cancellation|
|Distributed systems|A completed PATCH with a lost response could be mistaken for failure|Reconcile with GET and test a dropped response followed by a temporary outage|
|Database|An opaque calendar document could contain invalid item durations or duplicate estimates|Normalize current items, add constraints, guard related writes with CAS and test rollback on a bad color|
|Security|The app originally owned the schema. A test transport changed shared global state|Separate runtime grants and migration role, inject test clients, bind secrets to identity and service, constrain request fields|
|Operations|No way to correlate a client failure, no drain period, no recovery comparison|Add JSON request logs, opt-in metrics, 25-second shutdown drain and an isolated backup comparison script|
|Frontend|Typing rebuilt day arrays. An overlap group rewrote every previous width on each insertion|Memoize visible occurrences and finish lane widths once per group. Extend simulated DOM checks to large calendars|

## Prioritized work

P0 denotes a release blocker for exposing real accounts. P1 should precede broader distribution. P2 needs workload evidence.

|Priority|Problem and next experiment|Benefit|Complexity|
|---|---|---|---|
|P0|Run the PostgreSQL script and Compose smoke job on a Docker host. Inspect plans and perform a recovery drill with restored encryption keys|Validates schema, grants, locks and recoverability that file fixtures cannot prove|Medium|
|P0|Capture and inspect six Playwright screenshots, exercise actual touch gestures and install on physical iOS|Detects layout, keyboard and timezone rendering defects beyond jsdom|Medium|
|P0|Exercise both deployed stacks with private test accounts, revoked tokens and TLS. Complete dependency scans|Validates origin forwarding, real Execute SQL and vulnerability status|Medium|
|P1|Choose a trusted proxy IP policy, add self-service session revocation and a controlled account recovery flow|Reduces shared-IP throttling and improves incident recovery|Medium|
|P1|Replace remaining panic-based validation with returned typed errors in small increments, starting at Edit and Apply|Clearer control flow, better cancellation diagnosis and library reuse|Medium|
|P1|Namespace Execute IDs by immutable installation and link subject. Add cursor pagination and deletion reconciliation|Prevents ID reuse after account switches and removes the full-list size ceiling|High|
|P1|Test both DST folds and nonexistent wall times against Luxon and Go. Add independent per-day axis labels on transition weeks|Consistent calendar labels at unusual timezone boundaries|Medium|
|P1|Add a retention policy for audit images, expired sessions and invitation records, and administrative deletion drills|Limits personal data retention and storage cost|Medium|
|P1|Test approved model quality with an opt-in synthetic evaluation budget. Record model version and validated price table|Measures real interpretation accuracy and meaningful estimated cost|Medium|
|P2|Benchmark windowed reads, dense schedules and per-change audit deltas before changing persistence|Reduces transfer and snapshot growth where justified|High|
|P2|Add trace spans or latency buckets if aggregate counters and request logs cannot explain tail latency|More precise bottleneck diagnosis without a mandatory telemetry cluster|Medium|
