# ADR 004 · Conditional remote completion with read reconciliation

Accepted.

**Problem and constraints.** Execute must remain usable on its own. Network failure can hide a successful mutation. Scheduler cannot make an atomic commit spanning two databases.

**Alternatives.** Sharing tables breaks ownership and upgrade independence. Polling all accounts wastes idle capacity. A durable outbox would need lease handling, retry limits, expiry and a decision about stale user intent.

**Decision.** Users issue a scoped bearer grant on Execute. Scheduler reads on demand and sends a conditional PATCH only after explicit confirmation. Execute guards by owner and updated_at. Follow a potentially successful request with a fresh read. Retry safe reads with bounded jitter.

**Trade-offs and failure modes.** Behavior is eventually reconciled on refresh. A remote edit may race the final check. A failed read leaves completion unconfirmed. Existing calendar history survives missing or completed tasks. Refresh needs the full task list.

**Revisit** if offline completion becomes a supported promise, account-link namespaces expand, or task histories require deltas and cursors.
