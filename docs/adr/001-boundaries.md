# ADR 001 · Modular monolith with an isolated scheduling package

Accepted.

**Problem and constraints.** A small ARM host needs reliable schedule approval, a calendar usable during provider outages and code that can be studied locally.

**Alternatives.** Service-per-domain would require network reliability between calendar and approval. A single handler package would make the algorithm easy to couple to infrastructure. Generic repositories for every row would obscure the aggregate transaction.

**Decision.** One Go executable owns one Scheduler database. The schedule package has no transport or database imports. A small provider interface sits at the nondeterministic boundary. Execute remains independently deployable.

**Trade-offs and failure modes.** Calendar and AI operations share a process and resource limits. A planner CPU spike can affect HTTP latency. Context cancellation, request caps and benchmarks bound the risk. Several root modules remain separated by file rather than compiler visibility.

**Revisit** when profiling shows resource isolation is necessary or several separately released clients need a standalone domain module.
