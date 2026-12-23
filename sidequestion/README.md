# `/btw` side questions

Ordinary chats, a task's MainAgent and the task's own Workers accept independent side questions. Type `/btw question` in the main input to ask one; an empty `/btw` or the "side question" button opens the history. Desktop uses a resizable side panel, phones a Drawer.

The answer comes from a snapshot of the Agent's context at the moment of asking, with streaming, follow-ups, stop and clear. Closing the panel, reloading the page or losing the SSE does not cancel the model request. Stop only affects the current side question; clear cancels it and deletes the side history, but keeps the snapshot of the main context.

## Design

It uses Go, norma, Next.js and the existing Markdown / ResizablePanel / Drawer / AlertDialog components, without changes to norma or new dependencies. The Planner, Workers inherited from other tasks and tool subtasks are not covered.

```mermaid
flowchart LR
    A[Main Agent QueryDeps] --> B[Actual Provider binding]
    B --> C[Immutable structured snapshot]
    B --> D[Main Agent's normal tool loop]
    C --> E[(Latest snapshot in PostgreSQL)]
    E --> F[Snapshot + recent answered side questions + question]
    F --> G[SideQuestionService: one Provider request]
    G --> H[(Separate side history and usage)]
    H --> I[Cumulative answer by SSE / side panel]
```

- `capture.go` only marks main-loop requests, in `Options.Deps.CallModel / CallModelSync`. The Provider decorator sits inside the concrete model, after the failover pool's outer choice, so it records the model really chosen; compaction and summary requests do not overwrite the snapshot.
- Snapshots are published at the start of a request, on a complete model reply and at the end of a run. A half-generated reply is never published. norma's `MessagesForAPI` keeps tool calls paired, and tool results enter the snapshot with the next main request or at the end of the run. An aborted stream keeps the last valid boundary.
- A JSON deep copy keeps the structured messages, system prompt, tool definitions and generation parameters. Inference holds neither the snapshot lock nor a database transaction.
- `SideQuestionService` calls the concrete Provider, summarizing first when needed. The final answer is retried once, with a reduced context, only when the first attempt exceeded the context before any text/tool call came out. It creates no agent session, is not connected to the tool executor, the main transcript, the activity stream or the task graph, and does not go through the task's model chain. The answer request keeps the tool definitions only for compatibility with the structured tool context; summary requests have none. New tool calls have no path to execution.
- One running request per parent conversation, four at most per server process, 120 seconds each. Side questions have their own cancel context under the service's lifetime.
- A request keeps a reference to the model profile and a non-sensitive identity digest; credentials are read from the current profile when it is sent. If the profile was deleted, or its model, protocol or address changed, the main Agent must run first to update the snapshot.

## Persistence and recovery

`db/schema.sql` creates `side_question_sessions` and `side_question_requests`. The first has the parent, latest snapshot, run number, version and clear version; the second the question, cumulative answer, state, model, snapshot time, usage, event sequence and paging ordinal.

The parent key is the conversation ID, or task ID + exploration ID + intent ID. Workers do not use the name of their reusable slot.

Snapshots are merged per parent and written every 250 ms, and the database compares `(run_id, version)` so an old version never overwrites a newer one. The chosen snapshot is saved again before a side question is accepted. The large in-memory copy is released after a successful save and kept as pending after a failure. The cumulative answer is written at most every 250 ms during streaming; the final state is saved at once, with limited retries on database errors.

On startup, leftover `running` requests become `interrupted`, keeping the partial answer and usage already stored; nothing is replayed. The last saved context is ready for the next question. An old conversation without a snapshot needs a main Agent run first: the context is never rebuilt from the UI's activity records.

Clearing raises the clear version and deletes the requests, and conditional updates keep late callbacks from writing them back. Deleting the parent relies on foreign key cascades; a Worker's soft delete removes the side data in the same transaction and refuses late snapshots. Task archiving first blocks new requests, waits for the main flow to stop, and cancels and waits for side questions to be stored; the archive format is v3 and still reads v1/v2, which have no side tables.

The history is kept in full and paged by ordinal, 20 items at most per page. A model request replays up to the last 20 successful questions and answers in full, limited by a token budget; older ones go to a separate rolling summary. When the main context exceeds the budget, only the old part of the side copy is summarized, keeping the recent structured tool calls and results. Summaries, progress and usage count towards the side question's concurrency, cancellation and 120-second limit. See [context budget](CONTEXT_BUDGET.md).

## HTTP

`{parent}` is one of these paths, with the usual authentication and ownership checks:

- `/api/conversations/{id}`
- `/api/tasks/{id}/chat`
- `/api/tasks/{id}/intents/{iid}`

| Request | Response and behavior |
| --- | --- |
| `GET {parent}/side-questions?before={ordinal}` | `items` from newest to oldest, separate `current` running state, `snapshot` metadata, `next_cursor`; cursor 0 means the newest page / no next page |
| `POST {parent}/side-questions` | JSON `{ "question": "…", "client_request_id": "UUID" }`; a new request returns 202 with the request object; the same ID and question return the existing one with 200 |
| `DELETE {parent}/side-questions` | cancels and clears the side questions of this parent |
| `GET /api/side-questions/{requestID}/events` | `snapshot` SSE events: `id` is an increasing sequence and `data` the full cumulative request object; `cleared` is sent on clear |
| `POST /api/side-questions/{requestID}/cancel` | explicit cancel; the final state can be read from the history or the SSE |

A question has at most 4000 characters. No snapshot, a changed model profile, a busy parent or an idempotency ID conflict return 409; the global concurrency limit returns 429. Every SSE connection starts with the cumulative state and does not depend on what the client received before. The frontend merges by request ID + sequence and drops old callbacks when the parent changes or is cleared.

## References

The independent request follows [Grok CLI's side-question.ts](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/utils/side-question.ts) and the run isolation [OpenCode](https://github.com/anomalyco/opencode/tree/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b). The context here uses norma's structured messages instead of joining text from the frontend's log.
