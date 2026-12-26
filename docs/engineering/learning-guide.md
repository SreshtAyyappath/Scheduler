# A guided code reading

1. **Trace one event.** Start at Editor in forms.tsx. Follow run in main.tsx, api in model.ts, decodeRequest in contract.go, handle in api.go and Edit in internal/schedule/edit.go. Locate the exact line that determines the owner. Try a foreign Account value in a handler test.
2. **Draw a timeline.** Work the example in [scheduling-engine.md](scheduling-engine.md) on paper. Run TestEndpointsAndLeapDay and read interval.go. Why does merging touching reservations preserve the free set even when the original reservations do not conflict?
3. **Break the planner safely.** Copy a case from TestRandomScheduleInvariants into a focused test. Change a proposed start to overlap an appointment. Inspect validation.go to see what stops acceptance even when the proposal already exists.
4. **Simulate a lost reply.** Read TestConcurrentReplayAndIsolation, then follow history.go and postgres.go. Identify the transaction's point of serialization. Compare the effect of changing a request key with changing the version.
5. **Cross the network.** Read TestRemoteAmbiguity and the sibling schedulerComplete handler. Explain why a connection timeout cannot tell you whether the database committed. Compare that uncertainty with a failed local transaction.
6. **Trace a credential without printing it.** Read seal and reveal in credentials.go. Run TestKeyVersionAndTamper. Explain why changing the associated owner invalidates authentication. Use the threat model to identify what remains visible in a stolen database.
7. **Measure before editing.** Reproduce the benchmark in performance.md. Add a dense fixture containing overlapping routines. Check whether the cost is in recurring expansion, sort, scoring or JSON. Record the hardware and retain the raw output.
8. **Read the release path.** Follow compose.yaml from database readiness to migration success and app health. Explain why running the old binary against migration 002 is unsafe. Run the recovery exercise on a disposable Docker host.

Once familiar, choose one item from [the review backlog](review.md). Begin with a failing test and a concrete success criterion. Write a new ADR only when the decision changes a meaningful boundary or operational trade-off.
