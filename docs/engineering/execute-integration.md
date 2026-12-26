# The Execute boundary

Execute owns title, identity, completion and deletion. Scheduler owns estimates, constraints and time blocks. The shared identifier is Execute's decimal string task ID within the configured installation. Multiple blocks may reference it. Keep the installation and account stable. An installation change needs a reviewed ID mapping.

The sibling files are `Execute/backend/scheduler.go`, `migrations/003_scheduler.sql`, `auth.go` and the standalone frontend token page. A user signs in on Execute, issues a revocable 90-day token and pastes it in Scheduler. Execute stores its digest. Scheduler validates it by reading tasks before storing its encrypted copy. Revocation on Execute and disconnection in Scheduler are distinct operations.

```mermaid
stateDiagram-v2
 [*] --> Pending
 Pending --> Scheduled: local block committed
 Scheduled --> Scheduled: finish one block
 Scheduled --> Confirming: explicit complete task
 Confirming --> Completed: GET reports completed
 Confirming --> Unknown: timeout or failed refresh
 Unknown --> Pending: refresh shows active
 Unknown --> Completed: refresh shows completed
 Unknown --> Missing: absent from full list
 Missing --> [*]: keep calendar history
```

|Failure|Observed behavior|Recovery|
|---|---|---|
|GET times out or receives 5xx|Up to three attempts within a 22-second operation deadline|Retry refresh after an outage|
|Invalid grant|Specific integration error|Issue another token and reconnect|
|Task edited after opening panel|Execute compares X-Task-Updated and returns 409|Refresh and confirm the new task|
|PATCH committed, reply lost|Scheduler performs GET, never automatically repeats the write|Check status before another explicit completion|
|Remote task list changed during preview|Acceptance compares the fresh task snapshot digest|Discard preview and replan|
|Remote change after acceptance check|Local save may still succeed|Reconcile via refresh. Calendar history remains|

Backoff in `execute.go` doubles from 100 ms with up to 50% additional jitter. Completion uses an idempotent state transition in Execute, preserving an existing completion timestamp. There is no claim that the service supports a general remote idempotency-key protocol. Encryption binds stored grants to their issuing origin. Changing the origin requires relinking, and the original origin is required for key rotation of existing grants. The full response is bounded to 8 MiB and duplicate task IDs are rejected. Large histories need pagination on both sides.

A local outbox would help a future promise to deliver offline actions. Today a user explicitly confirms a synchronous operation. A queued write could unexpectedly complete a task after the user changed it elsewhere. Read reconciliation is simpler. See TestRemoteAmbiguity and TestSiblingHandlers. The latter runs both muxes over pipes with a fixture replacing Execute's database driver.
