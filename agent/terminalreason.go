package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Autumn-27/norma/harness"
)

// runTrace retains the latest tool call so an interrupted run can identify the
// operation that was still in flight.
type runTrace struct {
	startedAt time.Time
	id        string
	name      string
	input     string
	at        time.Time
	pending   bool
}

func (t *runTrace) start(id, name, input string) {
	t.id, t.name, t.input, t.at, t.pending = id, name, input, time.Now(), true
}

func (t *runTrace) done(id string) {
	if id == t.id {
		t.pending = false
	}
}

var reasonHint = map[harness.TerminalReason]string{
	harness.ReasonCompleted:         "The model finished this turn normally but left no written summary. Rely on the facts and assets recorded by its tool calls",
	harness.ReasonMaxTurns:          "Step limit reached (MaxTurns). The run wrapped up and saved its facts and assets. The intent is marked exhausted, so the Planner can try another direction; it is not a failure",
	harness.ReasonTimeout:           "Time budget of the run reached (MaxDuration). Running tools were interrupted, the facts and assets found were saved, and the intent is marked exhausted",
	harness.ReasonModelError:        "The model or API call failed (network, authentication, rate limit, provider 5xx and so on). After all retries the intent is marked blocked. It was barely explored; check its run (get_worker_trace) before sending it again or trying another way",
	harness.ReasonBlockingLimit:     "The context reached its hard limit and the request was not sent. Use a narrower intent or shorten what the tools return",
	harness.ReasonPromptTooLong:     "The prompt is too long and all attempts to compact the context were used",
	harness.ReasonImageError:        "The current model does not support the images in this turn. Use a model with vision or avoid tools that return images",
	harness.ReasonStopHookPrevented: "A Stop hook kept this turn from ending and the run could not continue. Check whether the task Guard rules are too strict",
	harness.ReasonHookStopped:       "A tool or hook stopped the run on purpose, for example because of an out-of-scope target or a forbidden command. Check the blocking message in the last tool_result",
	harness.ReasonAbortedStreaming:  "The run was cancelled while the model was writing its answer",
	harness.ReasonAbortedTools:      "The run was cancelled while a tool was running",
}

// terminalText renders a terminal event with no final text into a compact summary
// and a Markdown detail block.
func terminalText(ctx context.Context, term *harness.Terminal, tr *runTrace) (string, string) {
	reason := term.Reason
	aborted := reason == harness.ReasonAbortedStreaming || reason == harness.ReasonAbortedTools
	// Prompt may return ctx.Err directly without a terminal event. Preserve the
	// cancellation cause instead of falling back to an empty/unknown terminal reason.
	if reason == "" && ctx.Err() != nil {
		aborted = true
	}

	var sum string
	if aborted {
		_, short, _, ok := AbortReason(ctx)
		if !ok {
			short = "The reason for the cancellation could not be found"
		}
		stage := "during the run"
		switch reason {
		case harness.ReasonAbortedStreaming:
			stage = "while the model was answering"
		case harness.ReasonAbortedTools:
			stage = "while a tool was running"
		}
		sum = "(Run interrupted: " + short + "; stopped " + stage + progressSuffix(term, tr) + ", not finished)"
	} else if reason == harness.ReasonMaxTurns || reason == harness.ReasonTimeout {
		sum = "(Run budget reached (" + string(reason) + "); facts were saved" + progressSuffix(term, tr) + "; no written summary this time)"
	} else {
		hint := terminalReasonHint(reason)
		sum = "(No written summary, final state " + terminalReasonLabel(reason) + ": " + firstLine(hint, 80) + ")"
	}

	var b strings.Builder
	b.WriteString(sum)
	b.WriteString("\n\n")
	displayReason := terminalReasonLabel(reason)
	fmt.Fprintf(&b, "- **Final state**: `%s` - %s\n", displayReason, terminalReasonHint(reason))
	if aborted {
		code, _, why, ok := AbortReason(ctx)
		if ok {
			fmt.Fprintf(&b, "- **Reason** (`%s`): %s\n", code, why)
		} else {
			b.WriteString("- **Reason**: not available; the cancellation may have come without a named reason\n")
		}
	}
	if term.Err != nil {
		fmt.Fprintf(&b, "- **Underlying error**: `%v`\n", term.Err)
	}
	if aborted && strings.TrimSpace(term.Text) != "" {
		b.WriteString("- **Partial output before the cancellation**:\n\n")
		b.WriteString(term.Text)
		b.WriteString("\n\n")
	}
	if term.Turns > 0 {
		fmt.Fprintf(&b, "- **Done**: %d model turns\n", term.Turns)
	}
	if !tr.startedAt.IsZero() {
		fmt.Fprintf(&b, "- **Duration of this run**: %s\n", roundDur(time.Since(tr.startedAt)))
	}
	if u := term.Usage; u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 {
		fmt.Fprintf(&b, "- **Total tokens**: input %d / output %d / cache read %d / cache write %d\n",
			u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
	}
	if tr.name == "" {
		b.WriteString("- **Tool calls**: the run ended before making any\n")
	} else if tr.pending {
		fmt.Fprintf(&b, "- **Tool running at the interruption**: `%s` (for %s, **no result**)\n\n  ```json\n  %s\n  ```\n",
			tr.name, roundDur(time.Since(tr.at)), firstLine(tr.input, 300))
	} else {
		fmt.Fprintf(&b, "- **Last tool before the interruption**: `%s` (returned normally)\n", tr.name)
	}
	return sum, b.String()
}

func terminalReasonLabel(reason harness.TerminalReason) string {
	if reason == "" {
		return "context_canceled"
	}
	return string(reason)
}

func terminalReasonHint(reason harness.TerminalReason) string {
	if hint := reasonHint[reason]; hint != "" {
		return hint
	}
	if reason == "" {
		return "The run context was cancelled but no final event was produced"
	}
	return "Unknown final state; a new TerminalReason may exist and needs a description"
}

func progressSuffix(term *harness.Terminal, tr *runTrace) string {
	var parts []string
	if term.Turns > 0 {
		parts = append(parts, fmt.Sprintf("%d turns", term.Turns))
	}
	if !tr.startedAt.IsZero() {
		parts = append(parts, roundDur(time.Since(tr.startedAt)))
	}
	if len(parts) == 0 {
		return ""
	}
	return ", after running for " + strings.Join(parts, " / ")
}

func roundDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	case d < time.Hour:
		return d.Round(time.Second).String()
	default:
		return d.Round(time.Minute).String()
	}
}
