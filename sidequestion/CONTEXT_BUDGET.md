# Long side conversations and the context budget

## Open source implementations compared

- [Grok CLI side context](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/agent/agent.ts#L739): takes excerpts of recent user and assistant text, with a budget of about 2000 characters and 400 at most per message. It keeps no history of consecutive side questions there.
- [Grok CLI independent request](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/utils/side-question.ts): its own cancel signal, an output limit of 2048 tokens when the model supports it, and no tools.
- [Grok CLI main session compaction](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/agent/compaction.ts): estimates tokens, keeps recent content, updates the old summary with the new content and handles cuts across turns.
- [OpenCode session compaction](https://github.com/anomalyco/opencode/blob/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b/packages/core/src/session/compaction.ts): estimates the full request, reserves output/buffer, uses recent content plus a rolling summary, and summarizes without tools; its defaults are a recent budget of 8000 and a summary output limit of 4096 tokens.
- [OpenCode overflow recovery](https://github.com/anomalyco/opencode/blob/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b/packages/core/src/session/runner/llm.ts): only tries to recover before the assistant's output starts, and a recovered call does not enter the same path again.

From them come the separate output budget, recent content plus a rolling summary, and limited recovery. norma's structured messages and tool pairing are kept instead of Grok's text excerpts, and OpenCode's main session compaction events are not written to the main transcript.

## Budget and execution

- Messages use norma's estimate by UTF-8 bytes per content block with a 4/3 margin, plus the system prompt, tool schema and message envelope. It is an estimate, not the model's exact token count.
- Side output is limited to 8192 tokens by default, and never above the output limit of the main profile. The `ARTEX_BTW_MAX_OUTPUT_TOKENS` environment variable sets a limit from 256 to 32768; it changes neither the default model nor the main task's parameters.
- The input budget is the context window minus the output limit and a safety margin; an unknown window uses the platform's default 200K. The margin is 5% of the window, from 128 to 8192 tokens.
- Successful questions and answers load in increasing order, 20 per batch. At most 20 are kept in full, within 1/4 of the input budget and 16K tokens.
- The excess goes into the rolling summary, which carries its historical origin and context time. An old assistant answer is not new tool evidence; in a conflict the latest main snapshot wins.
- If the main context is still too long, only old messages of the copy are summarized, keeping at most 8K recent tokens; the cut never splits a tool call from its result. A single group that is too large goes entirely into the summary.
- Summary input is split safely by UTF-8 according to the window really left, with an output limit of 2048 tokens. An empty or truncated summary, a tool call or one above the budget is not cached. A side question makes at most 12 summary calls within the same 120 seconds; reaching the limit fails explicitly instead of looping.
- If the model first answers that the context is exceeded, before any text or tool call, the context is reduced further and retried once. If the estimate did not get smaller, recovery stops at once. Other model errors and partial streams never trigger it.
- All usage obtained, including summaries, failed attempts and cancellations, adds up in the same side request. When the Provider returns no usage only zero can be recorded; an estimate is never passed off as real usage.

## Persistence and interface

`side_question_sessions.memory` stores the summary of old questions, the ordinal it covers, and the summary of the main context cached by snapshot identity. `side_question_requests.context_info` stores the preparation stage, how many questions were really replayed, how summaries were used and the budget estimate.

A summary is only saved while its request is running and the clear version matches. Clearing also clears the cache, and late writes do not bring cleared data back. A new snapshot does not reuse the summary of an old one. Summary fields are saved in the v3 task archive; restoring an old v3 without them fills in an empty object, and v1/v2 still work.

POST accepts the request and returns first; preparation and compaction run in the background without holding the admission lock or a database transaction. The SSE/history show the stages: preparing, organizing the questions, compacting the copy, answering. A compaction failure is stored as the final failed state of that side question. The frontend keeps the error and restores the failed question as a draft, without covering the input with a toast.
