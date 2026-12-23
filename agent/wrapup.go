package agent

import (
	"strings"

	"github.com/Autumn-27/norma/harness"
)

// Wrap-up / settlement prompt: when an agent is stopped because its **steps ran out (MaxTurns)** or by
// **timeout (run_seconds/MaxDuration)**, the SDK's settlement phase injects this text so the agent
// stores what it found but did not write back, and then gives a one-sentence summary.
//
// It can be overridden per agent (stored in agents.wrapup_prompt); empty = the built-in default here.
// Only the **text** is editable: which tools are disabled and how many turns the wrap-up gets are
// fixed in the code.

// WrapupOverride, if set, returns the stored wrap-up prompt for an agent key and
// whether a non-empty one exists. Wired by the server to the agents table (like
// PromptOverride for system prompts). nil / empty → the built-in default is used.
var WrapupOverride func(agentKey string) (string, bool)

// WrapupMaxTurnsOverride, if set, returns the admin-configured turn budget for the
// wrap-up phase of an agent and whether a positive one exists. Wired to the agents
// table. nil / ≤0 → the built-in per-agent default (wrapupTurnDefaults) is used.
var WrapupMaxTurnsOverride func(agentKey string) (int, bool)

// Built-in wrap-up prompts by agent key. The worker reuses settleWrapUpPrompt (defined in worker.go),
// planner/mainagent have their own; anything else (custom agents) uses the generic one.
var wrapupDefaults = map[string]string{
	"worker":    settleWrapUpPrompt,
	"planner":   plannerWrapUpDefault,
	"mainagent": mainAgentWrapUpDefault,
}

// wrapupTurnDefaults: built-in turn budget of each agent's **wrap-up phase** (a value >0 in the
// settings overrides it).
// All get 10 turns, enough to store the results. Anything else uses genericWrapupTurns.
var wrapupTurnDefaults = map[string]int{
	"worker":    10,
	"planner":   10,
	"mainagent": 10,
}

const genericWrapupTurns = 10

const plannerWrapUpDefault = "The steps for this planning round are almost used up. Only [this round] is ending: the system will wake you again as the state changes, the task is not over, and you do not need to close the whole plan. Put the conclusions you already reached to use so the round is not wasted, but [do not force intents just to wrap up] (0 intents this round is still completely normal): (1) if you already identified directions that [should be sent now], submit them in one add_intent call (do not hold back what is ready); (2) for goals already proven by a finding/fact, call prove_goal to mark them met (do not miss any); (3) if you identified a serial exploitation chain that needs several steps, record it with TodoWrite so the next wake-up can continue. Then end the round; no summary text is needed."

const mainAgentWrapUpDefault = "Your steps are almost used up and this interaction is about to end. Do not start new exploration/operations. **In one separate plain-text sentence**, tell the user the current progress, the key conclusions and the suggested next step."

const genericWrapUpDefault = "You are about to be stopped because the budget ran out. First write back finished results that were not saved yet, then **in one separate plain-text sentence** sum up what you did and the key conclusions (this sentence is shown as the result of this run)."

// WrapupDefault returns the built-in default wrap-up prompt for an agent key —
// used by the admin UI as the "restore default" value and empty-field placeholder.
func WrapupDefault(agentKey string) string {
	if d, ok := wrapupDefaults[agentKey]; ok {
		return d
	}
	return genericWrapUpDefault
}

// WrapupTurnsDefault returns the built-in wrap-up turn budget for an agent key —
// used by the admin UI as the "0 = default N" hint.
func WrapupTurnsDefault(agentKey string) int {
	if n, ok := wrapupTurnDefaults[agentKey]; ok {
		return n
	}
	return genericWrapupTurns
}

// resolveWrapup returns the effective wrap-up prompt: the DB override (if set and
// non-empty) over the built-in default.
func resolveWrapup(agentKey string) string {
	if WrapupOverride != nil {
		if t, ok := WrapupOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return WrapupDefault(agentKey)
}

// resolveWrapupTurns returns the effective wrap-up turn budget: a positive DB
// override over the built-in per-agent default.
func resolveWrapupTurns(agentKey string) int {
	if WrapupMaxTurnsOverride != nil {
		if v, ok := WrapupMaxTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return WrapupTurnsDefault(agentKey)
}

// wrapupSettlement builds the settlement config for an agent's run. Prompt and the
// turn budget are admin-editable per agent; disabled tools are code-owned policy so
// a user can't edit away the "stop probing" guardrail. Resolved fresh each run
// (reads DB live), so edits apply on the next run without a restart.
func wrapupSettlement(agentKey string, disabledTools []string) *harness.Settlement {
	return &harness.Settlement{
		Prompt:        resolveWrapup(agentKey),
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
}

// ---------- Wrap-up prompt for the task-level timeout ----------
//
// It is **separate** from the per-run one: per-run means "this run's budget is used up", the task
// timeout means "the whole task is about to end". They often say the opposite (above all for the
// planner: per-run says "do not stop, keep planning", the task timeout says "stop planning and give
// the final verdict"). Only worker/planner have it.

// WrapupTaskTimeoutOverride / …TurnsOverride: DB override of the task timeout prompt and turns (wired
// to agents.task_timeout_wrapup_prompt / _max_turns, worker/planner only).
var (
	WrapupTaskTimeoutOverride      func(agentKey string) (string, bool)
	WrapupTaskTimeoutTurnsOverride func(agentKey string) (int, bool)
)

var taskTimeoutWrapupDefaults = map[string]string{
	"worker":  workerTaskTimeoutDefault,
	"planner": plannerTaskTimeoutDefault,
}

const workerTaskTimeoutDefault = "**The whole task reached its time limit and is about to end** (not the budget of this run; the whole exploration is out of time). This is the last chance: (1) save [everything] you identified but have not written back: new assets with insert_assets, conclusions/facts with record_fact, confirmed findings with report_finding; (2) do not start any new command/probe; (3) **finally, in one separate plain-text sentence**, sum up your key conclusions on this intent."

const plannerTaskTimeoutDefault = "**The whole task reached its time limit and is about to end** (not this round; the whole task ends). Based on [all] current facts and findings, judge the goals one last time: for goals proven by evidence call prove_goal to mark them met (do not miss any). **Do not create any new intents** (they would not run anymore). Finish after that; no summary text is needed."

// TaskTimeoutWrapupDefault returns an agent's built-in task timeout prompt (for the
// placeholder/restore default).
func TaskTimeoutWrapupDefault(agentKey string) string {
	return taskTimeoutWrapupDefaults[agentKey] // returns an empty string when not configured (mainagent/chat)
}

// resolveTaskTimeoutWrapup: DB override (non-empty) > built-in default. An empty string means the
// agent has no task timeout prompt (not worker/planner), and the caller should use the per-run one.
func resolveTaskTimeoutWrapup(agentKey string) string {
	if WrapupTaskTimeoutOverride != nil {
		if t, ok := WrapupTaskTimeoutOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return TaskTimeoutWrapupDefault(agentKey)
}

func resolveTaskTimeoutTurns(agentKey string) int {
	if WrapupTaskTimeoutTurnsOverride != nil {
		if v, ok := WrapupTaskTimeoutTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return resolveWrapupTurns(agentKey) // the per-run turns by default
}

// wrapupSettlementForTask builds settlement for a worker/planner run that is aware
// of the task deadline. See §5 of the design doc:
//   - clamped=true  → the run was clamped by the task deadline: a Timeout wrap-up = the task time is
//     over → task timeout prompt;
//     a MaxTurns wrap-up = steps ran out first and the task still has some minutes → per-run prompt.
//   - clamped=false → plenty of time left: both reasons use the per-run prompt (same as
//     wrapupSettlement).
//
// The harness's PromptByReason picks by the **actual** reason at wrap-up time, so nothing can be
// mismatched when building.
func wrapupSettlementForTask(agentKey string, disabledTools []string, clamped bool) *harness.Settlement {
	perRun := resolveWrapup(agentKey)
	st := &harness.Settlement{
		Prompt:        perRun, // fallback (also the value for both reasons when not clamped)
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
	if clamped {
		if tt := resolveTaskTimeoutWrapup(agentKey); tt != "" {
			st.PromptByReason = map[harness.TerminalReason]string{
				harness.ReasonTimeout:  tt,     // task time is over
				harness.ReasonMaxTurns: perRun, // steps ran out first, the task still has time
			}
			st.MaxTurns = resolveTaskTimeoutTurns(agentKey)
		}
	}
	return st
}
