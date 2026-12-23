package agent

import (
	"context"
	"errors"
	"fmt"
)

// AbortCause names why an agent run's context was cancelled. Every cancellation
// site should attach one so the activity trace can report the real initiator.
type AbortCause struct {
	Code  string
	Short string
	Text  string
}

func (c *AbortCause) Error() string { return c.Text }

func cause(code, short, text string) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: text}
}

// Causef builds a cause that includes runtime-specific detail.
func Causef(code, short, format string, args ...any) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: fmt.Sprintf(format, args...)}
}

var (
	// Task-level execution context.
	AbortPausedByUser = cause("paused_by_user", "The user paused the task",
		"The user paused the task from the task controls. This Planner/Worker run was cancelled on purpose. Running intents go back to open and start again from the beginning when the task resumes")
	AbortPausedByOrchestrator = cause("paused_by_orchestrator", "An orchestration agent paused the task",
		"An orchestration agent called pause_task. This Planner/Worker run was cancelled on purpose. Running intents go back to open and run again when the task resumes")
	AbortTaskDeleted = cause("task_deleted", "The task was deleted",
		"The task is being deleted. Its running Planner, Workers and Main Agent were cancelled, and the result of this run will not be used")
	AbortPausedOnReload = cause("paused_on_reload", "The server restored the paused state of the task",
		"At startup the server restored the paused state saved in the database. This run was cancelled; normally no Agent is running at that point")
	AbortGoalMet = cause("goal_met", "The Planner decided that the task goal was reached",
		"The Planner decided that the goal was reached and marked the task as done, then cancelled the Workers still running. Those intents are marked stopped, not failed")
	AbortSettleDrainTimeout = cause("settle_drain_timeout", "The time to wrap up after the task timeout ran out",
		"After the timeout the task waited for running Workers to finish, but the 90 second grace period was not enough, so they were cancelled. The intents are marked exhausted; facts and assets already saved are kept")

	// Per-work context.
	AbortKilledByPlanner = cause("killed_by_planner", "The Planner ended this intent",
		"The Planner called kill_work to end this intent, usually because it went off track or is no longer useful. It is marked stopped and is not picked up again automatically")
	AbortWorkPausedByUser = cause("work_paused_by_user", "The user paused this Worker intent",
		"The user paused the running Worker. This call was cancelled and the intent is now paused. Intents, facts, findings and activity already saved are kept; it runs from the beginning when resumed")
	AbortWorkCancelledByUser = cause("work_cancelled_by_user", "The user deleted this Worker intent",
		"The user deleted the running Worker. This call was cancelled. Once the Worker stops writing, the intent is handled as the user chose: a soft delete only marks it as deleted and keeps its output; a permanent delete also removes the nodes that depend only on it")
	AbortWorkFinished = cause("work_finished", "The Worker finished normally and released its context",
		"The Worker finished normally and its resources were released. This is not an interruption; if it shows up in an interruption message, the cancellation and the end of the run happened at the same time")
	AbortPausedRaceGuard = cause("paused_race_guard", "New runs are refused while the task is paused",
		"While the task is paused no new run is started, so that a Worker does not start at the same moment as the pause. Intents already picked up go back to the queue")

	// Main Agent and standalone conversation contexts.
	AbortChatStoppedByUser = cause("chat_stopped_by_user", "The user stopped this reply",
		"The user clicked Stop and ended this run of the Main Agent or chat Agent. Activity already recorded is kept, and you can send another message")
	AbortChatPausedWithTask = cause("chat_paused_with_task", "The task pause also stopped the Main Agent chat",
		"When the user paused the task, the Main Agent reply in progress was cancelled too. Activity already recorded is kept; this message is not sent again when the task resumes")
	AbortChatTurnFinished = cause("chat_turn_finished", "This reply finished normally and released its context",
		"This reply finished normally and the server is releasing its resources. This is not an interruption; if it shows up in an interruption message, the cancellation and the end of the run happened at the same time")

	// Process-level and per-run hard backstop.
	AbortShutdown = cause("shutdown", "The server is shutting down",
		"The server received a stop signal and is restarting, updating or shutting down. All running Agents are cancelled. After the restart, intents left as running go back to open and run again")
	AbortRunHardTimeout = cause("run_hard_timeout", "The hard time limit of a single run was reached",
		"The run went past its time budget and the extra grace period. A model request or a tool took too long to return, so the run could not wrap up normally. Check the last tool call that did not return")
)

// AbortReason resolves the named cause attached to a cancelled run context.
func AbortReason(ctx context.Context) (code, short, text string, ok bool) {
	c := context.Cause(ctx)
	if c == nil {
		return "", "", "", false
	}
	var ac *AbortCause
	if errors.As(c, &ac) {
		return ac.Code, ac.Short, ac.Text, true
	}
	switch {
	case errors.Is(c, context.DeadlineExceeded):
		return "deadline_exceeded", "The parent context reached its deadline",
			"The parent context reached its deadline without a named reason: " + c.Error(), true
	case errors.Is(c, context.Canceled):
		return "canceled_no_cause", "The cancellation came without a reason",
			"The parent context was cancelled without a named reason. Record the reason in agent/cancelcause.go and use it where the cancellation happens", true
	default:
		return "other", firstLine(c.Error(), 80), c.Error(), true
	}
}
