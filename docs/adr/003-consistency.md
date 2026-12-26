# ADR 003 · One revision per personal calendar

Accepted.

**Problem and constraints.** A draft is computed over a snapshot. Any intervening edit, including a preference change, can invalidate the result. Users may retry after an ambiguous network failure.

**Alternatives.** Per-item versions allow independent writes but fail to detect a newly created commitment without another range check. Holding a transaction open across a provider request consumes a connection and blocks writers. Full event sourcing makes reads depend on historical replay.

**Decision.** Compare and increment one owner revision at READ COMMITTED. Store current items separately, with a per-item JSON payload and database-generated checked fields. Commit changed items, metadata, encrypted credentials when applicable and an owner-scoped replay receipt together. Store one undo image and append data-change snapshots.

**Trade-offs and failure modes.** Two unrelated edits can conflict. Historical snapshots grow with calendar size. A stale save returns a conflict. A later request with the same valid receipt gets current state. Migration 002 requires a coordinated writer stop.

**Revisit** when concurrent editing or history storage becomes a measured problem. Consider per-change audit deltas and range reads before replacing the aggregate version.
