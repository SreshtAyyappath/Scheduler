# Competing calendar writes

Two devices can both load revision 12. A writes a manual event. B accepts a preview from its earlier snapshot. Only the first successful conditional update can return one affected row. PostgreSQL rechecks the predicate against the current row after waiting for a concurrent writer. The loser rolls back and gets 409 stale_revision. This works across processes. A process mutex cannot provide that guarantee.

```mermaid
sequenceDiagram
 participant A as Device A
 participant B as Device B
 participant S as Scheduler
 participant P as PostgreSQL
 A->>S: put v12, key K
 B->>S: put v12, key L
 S->>P: UPDATE WHERE owner matches AND version=12
 P-->>S: one row, owner locked
 S->>P: sync items, append receipt K, commit v13
 S->>P: competing UPDATE at v12
 P-->>S: zero rows
 S-->>B: 409 stale_revision
 A->>S: retry K after lost reply
 S->>P: owner and K, compare fingerprint
 S-->>A: current state, no second write
```

See `api.go:handle`, `history.go:replay` and `postgres.go:savePostgres`. All application transactions use READ COMMITTED. No database transaction stays open during an external call. The final revision check closes the race between the initial read and commit. A draft is part of the versioned calendar. Manual writes require first resolving the draft. Metadata changes, including a successful paid test, can also invalidate an old view.

The Idempotency-Key header is optional. For put, occurrence, delete, prefs, undo, accept, discard and adjust the frontend creates a key once and retries one transport failure with identical bytes. The fingerprint covers the parsed request and operation. A reused key with a different body returns 409 idempotency_conflict. A successful replay returns the current state, which may include later edits. Cross-tenant keys are independent. Paid interpretation, login and credentials are excluded. One in-flight plan or test per account is allowed per server process. Two replicas may both incur provider charges before one loses the commit.

The development file uses a mutex and atomic rename. It restores prior in-memory state on failed persistence. It is single-process only and does not provide database durability. Compare TestFailedCommitAndCancellation with TestPostgres. The latter deliberately violates the color check after a successful version update and verifies rollback from another connection.
