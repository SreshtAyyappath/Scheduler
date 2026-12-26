# ADR 002 · Greedy placement over explicit gaps

Accepted.

**Problem and constraints.** Hard windows and fixed commitments must be preserved while accommodating preferences, split permissions and deadlines over up to seven days.

**Alternatives.** The original five-minute exhaustive scan allocated 3.44 MB per plan. Interval trees speed individual overlap searches but add maintenance when every gap must be inspected. A solver could optimize global objectives with a larger modeling and deployment burden.

**Decision.** Intersect a civil-day window, merge expanded reservations, subtract them, then score a bounded candidate set. Reserve existing flexible placements until an alternative succeeds. Validate again before saving and at acceptance.

**Trade-offs and failure modes.** A high-priority task may leave a gap unusable for a later task. Split placement can fail despite an alternative packing. The planner reports that failure and preserves original blocks. The measured 2,000-event median dropped from 18.057 ms to 0.222 ms on a historical workload.

**Revisit** after collecting reproducible false-infeasibility examples or missing the dense-week latency budget. Try limited backtracking before a solver.
