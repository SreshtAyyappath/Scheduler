# Conversational edits and preview interpretation

Ordinary chat uses native OpenAI function calls in `conversation.go`. See [Revising intentions](architecture.md#revising-intentions). The following schema applies to goal and preview interpretation.

`planning_service.go:propose` is the application boundary. It rate-limits, loads pending tasks, selects the local or OpenAI provider and calls the interval planner. There is no shared provider key and no automatic provider fallback.

```mermaid
flowchart LR
 Request --> Context[buildContext]
 Context --> Provider[promptV4]
 Provider --> Parse[scheduler_intent_v4]
 Parse --> Policy[Explicit removal check]
 Policy --> Plan[Calendar.BuildPreview]
 Plan --> Validate[Calendar.Apply on a copy]
 Validate --> Preview
 Preview --> Adjust
 Adjust --> Validate
 Preview --> Accept
 Accept --> Revalidate[Refresh tasks and revalidate]
 Revalidate --> Compare[Conditional database transaction]
```

The context builder selects active goals, nearby events, task titles and scheduling metadata. Notes, provider keys, account names and internal IDs are omitted. The user request is a separate field. Imported strings sit under untrusted. The system prompt says to interpret the request only. Labels and prompts cannot prove immunity to injection. The safety boundary is a narrow schema, owner-scoped tools, deterministic checks and reversible writes.

The response schema derives from interpretation and suggestion, requires all fields and disallows additions. parseIntent checks the exact field set, JSON types, duration, horizon and clock bounds. The model can propose grouped suggestions or one legacy extra activity, one protected substring and one exact removal title. Natural-language removal also requires an explicit verb in the user prompt. This is an English heuristic. The optional preview heuristic reserves existing commitments. Direct conversational edits may change a future commitment. Completed events stay protected on both paths. A malformed reply cannot commit a proposal.

The provider has a 24 KB context bound, configurable completion ceiling, 16-second per-attempt timeout and at most two transient retries. Connection errors are surfaced. Rate limits and exhausted quota have distinct codes. Measurements include provider call latency, failures and reported token totals. Usage is recorded independently of calendar saves. An ambiguous provider timeout or a lost version race can still cost money. There is no currency estimate without a validated model pricing snapshot.

Run `go test -v -run 'TestIntentEvaluation|TestPromptBoundary|TestCredentials'`. The six deterministic requests exercise local intent extraction, a strict round trip, workload feasibility and protected appointments. The mock HTTP tests cover authentication, quota and failure responses. TestPromptBoundary verifies that a hostile title is data and a secret note is absent. These tests do not measure OpenAI's accuracy. A paid evaluation would require a separate explicit opt-in with synthetic fixtures, a pinned model and a spending cap. No paid evaluation was run.

## From a goal to a revision

Both the calendar composer and Goals use `POST /api/plan`. GoalMode tells the interpreter to extract outcomes and disables removal. The original input appears above the suggestions. Effort, cadence, focus and reasons are estimates. A question is a saved draft with no mutations. Only a reply, skip or discard can resolve it. An answer uses the original provider and original request, even if a client submits a different mode. In OpenAI mode that second interpretation can incur charges.

`goal_interpretation.go:ideasFor` assigns fresh IDs, uses existing category colours, and restricts hard windows to literal times in the request and requirement. Unknown exam dates stay open. The local parser recognizes explicit ISO dates and resolves “end of January” to the next matching month end in the user's zone. Relative targets such as “next month” remain text unless clarified. The preview shows resolved dates. Phrase matching is heuristic and cannot prove that the model interpreted the user's meaning. Always check a proposal before accepting.

`localGoals` uses a small English vocabulary and configurable study, exercise, office and sleep preferences. It recognizes simple appointments such as “Call from 09:00 to 09:30”. Conjunctions can split a single objective and unrecognized phrases can become generic goals. Local mode offers editable defaults. For richer interpretation select OpenAI or use manual entry.

```mermaid
stateDiagram-v2
    Calendar --> Question: essential detail missing
    Question --> Preview: reply or skip
    Question --> Calendar: discard
    Calendar --> Preview: interpret
    Preview --> Preview: revise idea and rerun engine
    Preview --> Adjusted: edit block time
    Adjusted --> Adjusted: edit block time
    Adjusted --> Calendar: accept or discard
    Preview --> Calendar: accept or discard
```

`POST /api/revise` accepts a draft idea ID and an optional replacement item. Omitting the item removes that suggestion. The server checks the revision, task snapshot, ID and kind. It reuses Calendar.Recipe and runs the planner again without calling the provider. Once a specific block time has been adjusted, regenerating the whole plan would overwrite that choice, so revision is disabled. Discard and start again to change the goal after that point. Draft text is stored with the private calendar until resolution. Approved goals retain the requirement, focus and first step in their notes.

## Life descriptions and clarification

The regression fixture in `testdata/life.txt` used to produce eleven candidates. The initial question returned before the count check, so answering exposed the failure. `lifeClauses` groups related phrases before effort estimation. `TestLifeRequest` exercises the six resulting areas through HTTP, acceptance and undo.

The private draft retains the original prompt and ordered conversation. Each reply uses the saved mode and day. OpenAI can ask up to three distinct questions. Local GRE timing resolves supported English dates and relative intervals in the account zone. Approximate months stay in notes and unknown dates leave the deadline open. Local interpretation remains heuristic.

`providerPart` estimates output space against MAX_TOKENS before a paid call. `stageWork` budgets 160 estimated new jobs per preview. Remaining topics appear in the review and populate the next editor on acceptance. That editor holds unsaved text in memory until submitted. No follow-up provider request runs automatically. The existing request byte budget, context limit and engine job limit still apply.

## Investigating a failed connection test

Open Settings → AI configuration → Technical details after an error. The Scheduler request ID identifies the local call. The x-request-id value identifies the final upstream response when supplied. A local rate_limit error has no upstream details. The upstream error object is discarded after classification. The error.message summary uses fixed text because upstream messages can echo secrets. Only validated identifiers and numeric or duration headers reach the owner. Do not log the request, Authorization header or raw response.

`provider_errors.go` checks billing, credentials and model restrictions before throttling. Generic insufficient_quota does not identify a particular billing cause. Check the owning API project. Unexplained 429s and ambiguous transport failures are not automatically retried. Confirmed throttling and selected server errors have two retries with jitter. Retry-After accepts seconds or HTTP dates. A wait over five seconds, an invalid header or inadequate remaining context time stops the retry loop. Long waits surface to the caller.

`store.addUsage` persists reported usage before proposal validation. PostgreSQL increments under the calendar row lock and ordinary saves preserve the current counter. File mode performs the same merge under its mutex. Successful test requests and planning turns count once, including responses whose structured output was rejected. Prompt and completion counts are added when total_tokens is absent. A timeout, missing usage, crash before persistence or storage failure can leave the counter below the provider’s billing record. It is cumulative across key changes. Earlier missed usage cannot be inferred.

Run `go test -run 'TestProvider|TestCredentials'` and `npm run dom` for simulated failure, redaction, retry and usage checks. These tests never call OpenAI.

## Interactive assistant

`POST /api/chat` uses the native timetable tool described in [architecture.md](architecture.md#revising-intentions). The goal preview prompt above is separate. The model can ask for additional dates or pending Execute tasks within the turn. Provider fragments stay internal until validation and persistence finish. Conversation-only replies use empty arrays.

`assistantContext` selects the newest turns first within an estimated 10,000-token history budget, then restores chronological order. It approximates three UTF-8 bytes per token. Long excerpts preserve the beginning and end with an omission marker. Up to 80 turns are stored per active conversation. Memory selection has a separate estimated 1,500-token budget, ranked by shared words with recent entries winning ties. Private calendar event notes are excluded. Goal descriptions and pending activity descriptions are bounded excerpts. The whole serialized context has a 96,000-byte limit.

See `TestLongConversationAndRelevantMemory`, `TestExecuteOnlyWhenRequested`, `TestNoReplyWhenCalendarSaveFails` and `TestSaturdayGames`. These use isolated calendars and simulated model responses. They measure implementation behaviour, not model understanding.
