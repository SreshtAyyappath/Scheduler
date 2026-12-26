# 006 · Model-authored timetable and atomic application

## Decision

The earlier assistant could accept a valid replacement batch that omitted the requested booking. Later checks also refused valid rearrangements outside a computed conflict chain. Keep the requested booking check, let the model compose the timetable and validate the complete result once per attempt.

```mermaid
sequenceDiagram
    participant UI as Calendar
    participant API as Scheduler
    participant AI as OpenAI
    participant DB as Store
    UI->>API: Message and revision
    API->>DB: Read authenticated snapshot
    API->>AI: Message and scoped context
    AI-->>API: Advice or timetable
    opt Invalid timetable and budget remains
        API->>AI: Validation feedback and unchanged base
        AI-->>API: Corrected timetable
    end
    API->>DB: Conditional save of validated state
    alt Version conflict
        API-->>UI: Stale revision
    else Committed
        opt Calendar changed
            API-->>UI: Authoritative calendar event
        end
        API-->>UI: Assistant completion
    end
```

## Alternatives and trade-offs

Replacing every stored event with the response could erase omitted entries and unrelated metadata. Instead, compute a diff using owner-scoped occurrence IDs and explicit removal instructions. Running the local planner afterward could override the user's requested arrangement. Reserve its scoring and placement rules for local mode and explicit previews.

One call usually suffices. The controller allows up to three calls including lookups and repairs. A provider may charge for failed attempts. Model judgments about leisure, external commitments and appropriate changes remain fallible. Completed history and explicit protection are checked independently. The prior schedule is available for undo. Calendar edits never cancel remote bookings. Revisit these choices if measured errors persist in real conversations.
