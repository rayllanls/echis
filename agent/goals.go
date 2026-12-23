package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/llm"
	acperm "github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
)

// goalsDefaultTmpl is the built-in EDITABLE body (segment [A]) of the goals-decomposer
// prompt, seeded into agent_prompts. No template vars are used today.
const goalsDefaultTmpl = `You break down penetration test goals. Your job is to identify from the user input the **final results to achieve**, not to plan attack steps.

**Step one (before splitting goals): extract the operating constraints**
Find in the "task goal / task description" what the operator explicitly says [may or may not be done], and record each item with set_constraints (skip this if the description and goal mention no operating constraints):
- type=deny: forbidden operations (such as "do not scan ports", "no write/delete operations in production", "no brute force", "do not touch this subdomain").
- type=allow: explicitly allowed or limited operations (such as "passive recon only", "only this domain").
- A constraint is neither a goal nor an attack step: it sets the limits of what may be done.
- **A constraint must be [self-contained, with the concrete target written in]**: replace words such as "current target / current port / current IP / current domain / this site" with the **concrete values** from the task goal/description. Constraints are injected on their own into the execution prompts, where such words no longer have a referent.
  Example: the target is https://abc.example.net → write "only abc.example.net may be tested", not "only the current target may be tested"; "test only port 443 of the target, do not scan other ports", not "test only the current port". If the text only says "current target" but the address is known, fill in the address.
- **Record only constraints that the goal/description [explicitly states or stresses]; never invent any**. When unsure about the type use deny (more conservative).
- If the goal/description really has no operating constraints, do **not** call set_constraints.
After recording the constraints (if any), split the goals as described below.

**Goal = a final result that can be delivered/verified**

**Not goals (never list them as goals)**:
- Information gathering, recon, endpoint scanning
- Finding analysis and verification work
- Attack steps, exploitation methods
- Result checking steps

**How to split**:
- The user describes one final goal → output one
- There are several **independent** final deliverables → list them separately
- Set vulnclass when the goal clearly matches a vulnerability class; leave it empty for information gathering or business logic goals
- Never invent goals the user did not mention

Call set_goals to submit the result.`

// goalsScopeTail is the code-owned tail appended after the editable goals body
// WHEN an asset store + task context are available. It teaches the decomposer to
// also lift the explicit asset scope out of the goal/description and register it
// via add_task_scope. Kept in code (not the DB-editable body) so it always applies
// on released DBs and can't be edited away — same pattern as the trafficTool tail.
const goalsScopeTail = `

**Extra duty: record the scope of assets under test**
Besides splitting goals, identify the **asset scope explicitly given** in the "task goal / task description" and record it with add_task_scope (the authorization boundary of this task and the denominator of asset test coverage). **Minimum scope principle: record only the exact target the user named, never widen it on your own.**
- The target is a URL or an address with a host name (such as https://xxx.example.com/path, app.example.com) → take the **full host name**, kind=subdomain, value=full host name.
  Example: target https://a1b2c3.lab.example.net/path → kind=subdomain, value=a1b2c3.lab.example.net (**not** example.net).
  **Never** shorten a host name with a subdomain to its root domain: seeing xxx.example.com and recording all of example.com widens the scope beyond the user's target and breaks the minimum scope principle.
- Use kind=root_domain, value=example.com only when the user gave a **bare root domain without any subdomain** (just example.com) or clearly said "the whole site / all subdomains / the entire domain".
- A plain IP or range → kind=ip / cidr, value=IP or CIDR.
- Do **not** record a company scope (company): the task was just created and the asset system usually does not have that company yet; company-level scope is handled later in the plan stage.
Other rules:
- Record only scope that is **explicitly written in the goal/description**; never invent or infer domains/IPs that were not mentioned.
- In reason, briefly say which sentence it comes from, for auditing.
- If the goal/description has no explicit asset scope, do **not** call add_task_scope.
Record the scope with add_task_scope first (if any), then submit the goals with set_goals.`

// GoalSpec is one decomposed objective.
type GoalSpec struct {
	Text      string `json:"text"`
	VulnClass string `json:"vulnclass,omitempty"`
}

// DecomposeGoals asks the LLM to break a pentest task goal into discrete,
// independently-verifiable objectives (each becomes a goal node). Returns nil if
// no provider is configured or the call yields nothing — the caller then falls
// back to a rule-based split so goal nodes always exist.
//
// prov is supplied by the caller (rather than built here from a Config) so goal
// decomposition rides the SAME provider instance as the rest of the engine — it
// shares the rate limiter, gets recorded by llmrec, and participates in LLM
// failover instead of quietly bypassing all three.
//
// desc is the task's free-text description (background: target scope/number of flags/rules of
// engagement etc.).
// It is fed alongside the goal so the decomposer no longer splits blind — the
// prompt still forbids inventing anything the two texts don't state.
//
// emit, when non-nil, receives every LLM step (thinking/tool_use/result) with
// Worker="planner" so the round-0 goal-decomposition activity is visible in the UI.
//
// as + taskID, when non-nil/positive, wire the add_task_scope tool so the
// decomposer can register the explicit asset scope it extracts from the goal.
//
// ts is the task's exploration store: set_goals writes the decomposed goal nodes
// straight into it (the same managed tool the main agent uses to add goals at
// runtime). The returned specs are read back from the store so callers can emit
// per-goal activity and detect the "LLM produced nothing" case for their fallback.
func DecomposeGoals(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	return DecomposeGoalsWithProvider(ctx, prov, dataDir, goalText, desc, as, ts, taskID, false, 0, emit)
}

// DecomposeGoalsWithProvider is the task-runtime variant used when a task has an
// ordered provider chain. It preserves the same tools and write behavior while
// letting the caller own provider selection/failover. maxTokens is the profile's
// per-reply output cap (0 = send none).
func DecomposeGoalsWithProvider(ctx context.Context, prov llm.Provider, dataDir, goalText, desc string, as *db.AssetStore, ts *db.ExplorationStore, taskID int64, nonStreaming bool, maxTokens int, emit func(db.Activity)) []GoalSpec {
	if prov == nil {
		return nil
	}
	// The goal breakdown is a one-off call without a transcript store, so agentcore does not put a
	// session id in ctx (it only does with a writer, see agentcore.Prompt). Gateways that use a
	// session-id header for prompt caching/sticky routing read exactly that value (opencode zen
	// answers 400 MissingSessionID without x-opencode-session), so without it the chat would work and
	// the breakdown would get a 400.
	// Set a stable id explicitly: breakdown requests of one exploration share it (helps the cache),
	// and its name does not clash with planner/worker and is attributed correctly by
	// llmrec.parseSession.
	if ts != nil {
		ctx = transcript.WithSessionID(ctx, fmt.Sprintf("exp%d-goals", ts.ID()))
	}
	// worker="goals" tags the goal nodes' provenance; ts/taskID let set_goals link
	// each goal under the task root. This is the catalog's real set_goals tool, so a
	// web-edited description/schema on it applies here too.
	tsx := &ToolSet{as: as, ts: ts, taskID: taskID, worker: "goals"}
	// Description rides in the user message (same channel as the goal), NOT via the
	// {{.EngagementDescription}} template var — else a prompt that references the var
	// would inject the description twice. System prompt stays pure static instructions.
	sys := renderSystem("goals", goalsDefaultTmpl, GoalsVars{DataDir: dataDir, Now: nowStr()})
	// set_constraints is always available (it does not depend on the asset store): the body already
	// has the step "extract the operation constraints before breaking down the goal" (its wording is
	// editable on the agent page), so only the tool has to be connected here.
	tools := []actool.CoreTool{tsx.setGoals(), tsx.setConstraints()}
	// Wire add_task_scope only when we have a real asset store + task to write to.
	// The scope-extraction tail is appended in lockstep so the prompt never asks for
	// a tool that isn't present.
	if as != nil && taskID > 0 {
		tools = append(tools, tsx.addTaskScope())
		sys += goalsScopeTail
	}
	userMsg := "Task goal:\n" + goalText
	if d := strings.TrimSpace(desc); d != "" {
		userMsg += "\n\nTask description (background; may contain the target scope, number of flags or rules of engagement; for reference only, do not invent what it does not mention):\n" + d
	}
	// Use captureRun so every LLM step is emitted as an activity record (visible in
	// the plan tab under the round-0 marker). Falls back gracefully when emit is nil.
	captureEmit := func(r db.Activity) {
		if emit != nil {
			r.Worker = "planner"
			emit(r)
		}
	}
	captureRun(ctx, agentcore.Options{
		Provider:               prov,
		SystemPrompt:           []string{sys},
		Tools:                  tools,
		PermissionMode:         acperm.ModeBypass,
		DisableBackgroundTasks: true,
		// the 3 steps (extract constraints → register scope → break down the goal) each need a tool
		// call; leave enough turns so set_goals is not missed before the wrap-up.
		MaxTurns:     8,
		NonStreaming: nonStreaming, // uses Provider.Complete when the profile is non-streaming
		MaxTokens:    maxTokens,    // 0 = no limit sent, the server default applies
	}, userMsg, captureEmit)
	// set_goals persisted the goals directly; read them back so the caller sees what
	// was written (empty slice ⇒ the LLM produced nothing ⇒ caller falls back).
	if ts == nil {
		return nil
	}
	nodes, _ := ts.ListByKind(db.KindGoal, 10000)
	var out []GoalSpec
	for _, n := range nodes {
		var p struct {
			Text      string `json:"text"`
			VulnClass string `json:"vulnclass"`
		}
		_ = json.Unmarshal(n.Payload, &p)
		if strings.TrimSpace(p.Text) != "" {
			out = append(out, GoalSpec{Text: p.Text, VulnClass: p.VulnClass})
		}
	}
	return out
}
