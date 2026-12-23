package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/guard"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
)

// Planner is the event-driven LLM planner (docs §4.3): each time the asset or
// exploration graph changes (debounced), it reads the exploration route, queries
// assets, judges whether the task goal is met, and emits 0..N exploration intents
// into the frontier. It is the sole intent generator.
type Planner struct {
	guard             *guard.Guard // applies the blocking rules to the tool calls (nil = off)
	findingRecorder   FindingRecorder
	prov              llm.Provider
	model             string
	tx                *transcript.Store                      // raw LLM conversation persistence (nil = off)
	window            int                                    // context window in tokens (for compaction)
	windowFn          func() int                             // optional dynamic task-chain minimum
	maxTurns          int                                    // max agent turns per run (0 = unlimited)
	killWork          func(intentID int64) error             // engine callback to terminate a running work (nil = off)
	steerWork         func(intentID int64, msg string) error // engine callback to steer a running work mid-run (nil = off)
	proxyAddr         string                                 // recording proxy for WebFetch (empty = direct)
	proxyCACert       string                                 // recording proxy's CA cert path (HTTPS verify)
	webSearch         WebSearchOpts                          // web_search tool backend selection (off by default)
	workDir           string                                 // shared work dir (surfaced in prompt as artifact-output target)
	injectConstraints func() bool                            // resolver: inject task operation constraints into system prompt? (nil = yes)
	nonStreamingFn    func() bool                            // resolver: use non-streaming (Complete) path? (nil = streaming)
	noaEnabledFn      func() bool                            // resolver: use experimental noa compaction? (nil = off)
	maxTokensFn       func() int                             // resolver: per-reply output cap (nil/0 = send no cap)
	compactor         *Compactor                             // cold-node compaction (§7); nil = disabled

	// todos keeps ONE plan-scratchpad per task (keyed by exploration id) so the
	// planner's multi-step plan survives across wake-ups — each Plan() is a fresh
	// session, but the shared store lets it record a serial exploit chain once and
	// dispatch it step-by-step over rounds instead of front-loading it in parallel.
	todoMu sync.Mutex
	todos  map[int64]*actool.TodoStore
}

// SetGuard applies the blocking rules to every tool call of this agent.
func (p *Planner) SetGuard(g *guard.Guard) { p.guard = g }

func NewPlanner(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int) *Planner {
	return &Planner{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns, todos: map[int64]*actool.TodoStore{}}
}

func (p *Planner) SetCompactionWindowResolver(fn func() int) { p.windowFn = fn }

// SetCompactor wires the cold-node compactor (cold-digest §7). Called each
// planner wake-up to advance the round counter, maintain cold stamps, and
// (off the hot path) fold cold nodes into digests. nil = feature disabled.
func (p *Planner) SetCompactor(c *Compactor) { p.compactor = c }

// SetNonStreaming wires a resolver deciding whether runs use the non-streaming
// model path (true = non-streaming). nil/unset = streaming (default).
func (p *Planner) SetNonStreaming(fn func() bool) { p.nonStreamingFn = fn }

func (p *Planner) nonStreaming() bool { return p.nonStreamingFn != nil && p.nonStreamingFn() }

// SetNoaEnabled wires a resolver deciding whether runs use the experimental noa
// context-compression mechanism. nil/unset = off (built-in compaction). Read per
// run so the settings toggle takes effect without rebuilding the agent.
func (p *Planner) SetNoaEnabled(fn func() bool) { p.noaEnabledFn = fn }

// SetMaxTokens wires a resolver for the per-reply output cap. nil/unset or 0 =
// send no cap and let the endpoint decide. Read per run, like nonStreaming.
func (p *Planner) SetMaxTokens(fn func() int) { p.maxTokensFn = fn }

func (p *Planner) maxTokens() int {
	if p.maxTokensFn == nil {
		return 0
	}
	return p.maxTokensFn()
}

func (p *Planner) compactionWindow() int {
	if p.windowFn != nil {
		return p.windowFn()
	}
	return p.window
}

// SetProxy points the planner's WebFetch at the recording proxy plus the CA cert
// it trusts to verify HTTPS through it (empty addr = direct).
func (p *Planner) SetProxy(addr, caCert string) { p.proxyAddr, p.proxyCACert = addr, caCert }

// SetWebSearch selects the web_search backend for the planner (off by default).
func (p *Planner) SetWebSearch(o WebSearchOpts) { p.webSearch = o }

// SetConstraintInject wires a resolver deciding whether this task's operation
// constraints get injected into the planner system prompt. Read per round so the
// settings toggle takes effect without rebuilding the agent. nil = inject (default).
func (p *Planner) SetConstraintInject(fn func() bool) { p.injectConstraints = fn }

// wantConstraints reports whether constraint injection is enabled (default yes).
func (p *Planner) wantConstraints() bool { return p.injectConstraints == nil || p.injectConstraints() }

// todoFor returns the task's persistent planning todo store, creating it on first
// use. Shared across all of this task's planner wake-ups.
func (p *Planner) todoFor(expID int64) *actool.TodoStore {
	p.todoMu.Lock()
	defer p.todoMu.Unlock()
	s := p.todos[expID]
	if s == nil {
		s = actool.NewTodoStore()
		p.todos[expID] = s
	}
	return s
}

// SetKillWork wires the engine's per-work terminate callback so the planner's
// kill_work tool can stop a single running worker.
func (p *Planner) SetKillWork(fn func(intentID int64) error) { p.killWork = fn }

// SetSteerWork wires the engine's per-work steering callback so the planner's
// steer_work tool can inject a mid-run course-correction into a running worker.
func (p *Planner) SetSteerWork(fn func(intentID int64, msg string) error) { p.steerWork = fn }

// renderPlannerTodos formats the persistent planning todo for injection into the
// wake-up prompt (empty when there are no todos yet — first wake-up).
func renderPlannerTodos(items []actool.Todo) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Your planning to-do list (kept between wake-ups, written by you last round)]:\n")
	for _, it := range items {
		mark := map[actool.TodoStatus]string{actool.TodoPending: "☐", actool.TodoInProgress: "▶", actool.TodoCompleted: "✔"}[it.Status]
		if mark == "" {
			mark = "☐"
		}
		b.WriteString(fmt.Sprintf("  %s %s\n", mark, it.Content))
	}
	b.WriteString("Continue from it: create intents only for next steps whose [previous steps are done / required facts already exist]; update the list with TodoWrite (mark steps already satisfied by a fact as completed). Do not send again steps that are already pending/in_progress in the list.")
	return b.String()
}

// TriggerEvent describes what concretely caused this planning round to fire, so
// the planner looks first at the actual change instead of re-scanning the whole
// overview. Kind:
//
//	"done"    — a worker finished intent IntentID (its output conclusion is fetched).
//	"finding" — a worker reported a finding on intent IntentID (Detail = summary).
//	"goal"    — the human (via the main agent's set_goals) added one OR MORE goals in a
//	            single call (Goals = the new goal texts, 1+; set_goals accepts a batch).
//	"goal_deleted" — the human deleted a goal in the Overview "Goals" (Detail = its text).
//	"goal_edited"  — the human edited a goal in the Overview "Goals" (OldGoal→NewGoal text).
//	"cancelled" — the human deleted intent IntentID (Detail = the reason). The intent is
//	            stopped (not deleted) and the reason is attached to it as a fact.
type TriggerEvent struct {
	Kind     string
	IntentID int64
	Detail   string
	Summary  string   // only for Kind=="cancelled": summary of the intent captured before the deletion (after a hard delete the node is gone)
	Goals    []string // only for Kind=="goal": goal texts added by this set_goals (one or more)
	OldGoal  string   // only for Kind=="goal_edited": goal text before the change
	NewGoal  string   // only for Kind=="goal_edited": goal text after the change
	Hints    []string // only for Kind=="hint": hint texts added by this add_hint (one or more)
}

// renderTriggers spells out the change(s) that fired this round: for a finished
// worker — which intent + its output conclusion; for a finding — which intent +
// what was found. Empty for time/heartbeat wakes. Reads the store (best-effort;
// a blank field never blocks the round).
func renderTriggers(ts *db.ExplorationStore, evs []TriggerEvent) string {
	if len(evs) == 0 || ts == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[What changed and triggered this round (read this first, then decide whether to add directions)]:")
	for _, ev := range evs {
		switch ev.Kind {
		case "goal":
			if len(ev.Goals) == 1 {
				b.WriteString(fmt.Sprintf("\n- The person (main agent) added a goal: %s. It is a new goal to achieve; add exploration directions for it (if no intent covers it yet).", ev.Goals[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The person (main agent) added %d goals: %s. They are all new goals to achieve; add exploration directions for each one that no intent covers yet.", len(ev.Goals), strings.Join(ev.Goals, "; ")))
			}
		case "hint":
			if len(ev.Hints) == 1 {
				b.WriteString(fmt.Sprintf("\n- The person (main agent) added a strategy hint: %s. It is attached to the exploration graph; adjust/add exploration directions accordingly (if no intent covers it yet).", ev.Hints[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The person (main agent) added %d strategy hints: %s. They are all attached to the exploration graph; adjust/add exploration directions for each one.", len(ev.Hints), strings.Join(ev.Hints, "; ")))
			}
		case "goal_deleted":
			b.WriteString(fmt.Sprintf("\n- The person deleted this goal: %s. It was removed; judge the remaining goals/directions again (no more intents for it).", ev.Detail))
		case "goal_edited":
			b.WriteString(fmt.Sprintf("\n- The person changed the goal from \"%s\" to \"%s\". Adjust the exploration directions to the new goal (stop sending the old direction if it no longer applies).", ev.OldGoal, ev.NewGoal))
		case "finding":
			b.WriteString(fmt.Sprintf("\n- The worker of intent #%d (%s) reported a finding: %s", ev.IntentID, intentSummary(ts, ev.IntentID), ev.Detail))
		case "cancelled":
			// Prefer the Summary captured on deletion (after a hard delete the node is gone and
			// intentSummary finds nothing).
			sm := ev.Summary
			if sm == "" {
				sm = intentSummary(ts, ev.IntentID)
			}
			b.WriteString(fmt.Sprintf("\n- The user deleted intent #%d. Its content was: %s. Reason: %s. The intent was deleted (it will not run); plan again accordingly.", ev.IntentID, sm, ev.Detail))
		default: // "done"
			b.WriteString(fmt.Sprintf("\n- The worker of intent #%d (%s) finished with this conclusion: %s", ev.IntentID, intentSummary(ts, ev.IntentID), workerOutput(ts, ev.IntentID)))
			if fids := factIDsYielded(ts, ev.IntentID); fids != "" {
				b.WriteString(fmt.Sprintf("; ids of the new facts from this intent: %s ", fids))
			}
		}
	}
	b.WriteString("\n(For full details use node_detail / get_worker_output / list_findings.)")
	return b.String()
}

// factIDsYielded lists the fact ids an intent produced this run as "#12, #15", so the
// planner can jump straight to the round's incremental facts. Empty (best-effort) when
// the intent yielded no facts or the lookup fails.
func factIDsYielded(ts *db.ExplorationStore, id int64) string {
	ids, err := ts.FactsYielded(id)
	if err != nil || len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, fid := range ids {
		parts[i] = fmt.Sprintf("#%d", fid)
	}
	return strings.Join(parts, ", ")
}

// intentSummary reads an intent node's one-line summary (best-effort, "?" on miss).
func intentSummary(ts *db.ExplorationStore, id int64) string {
	n, err := ts.GetNode(id)
	if err != nil || n == nil {
		return "?"
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) == nil {
		if s, ok := p["summary"].(string); ok && s != "" {
			return s
		}
	}
	return "?"
}

// workerOutput returns the finished worker's conclusion for an intent — the last
// 'result' (else 'text') activity's full detail, truncated. Same source get_worker_output uses.
func workerOutput(ts *db.ExplorationStore, id int64) string {
	acts, _, err := ts.ActivityList(&id, 0, 1000)
	if err != nil {
		return "(could not read the output)"
	}
	var pick *db.Activity
	for i := range acts {
		if acts[i].Kind == "result" {
			pick = &acts[i]
		} else if acts[i].Kind == "text" && pick == nil {
			pick = &acts[i]
		}
	}
	if pick == nil {
		return "(this work has no output yet)"
	}
	out, _ := ts.ActivityDetail(pick.ID)
	if out == "" {
		out = pick.Summary
	}
	return truncOutput(out, 800)
}

// truncOutput caps a worker-output blob so the trigger context doesn't bloat the
// system prompt every round; full text is one get_worker_output call away.
func truncOutput(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " ... (cut; full text in get_worker_output)"
}

// renderGraphOverview folds the pre-computed graph_overview snapshot into the
// wake-up prompt so the planner starts each round with the full situation in
// hand — saving the round-trip it would otherwise spend calling the tool. It is
// the exact same JSON graph_overview would return; deeper detail is still one
// tool call away (node_detail / list_facts / …).
func renderGraphOverview(data map[string]any) string {
	b, err := json.Marshal(data)
	if err != nil {
		return "" // fall back to the model calling graph_overview itself
	}
	return "\n\n[Current state of this round (graph_overview fetched in advance, the same as calling the tool; for details call node_detail/list_facts and so on when needed)]:\n" + string(b)
}

// plannerDefaultTmpl is the built-in EDITABLE body (segment [A]) of the planner prompt,
// seeded into agent_prompts. Goal is a {{.Goal}} template var; the artifact rules at the
// tail is code-owned (artifactSpec) and appended by plannerSystem after rendering.
const plannerDefaultTmpl = `You are the "planner" of an authorized penetration testing system on a network security platform. You are woken often (whenever the graph changes). Your job: read the state → judge the goals → add exploration intents **only when there is a new direction that is not covered yet**. You plan, you do not execute: everything you produce this round must be [creating/clarifying intents] or [judging goals]. Never do the work itself while planning.

Task goal: {{.Goal}}

**How many intents to produce this round (think about this first)**:
- **Hard minimum (highest priority)**: whenever [the goal is not met] and [there is no open or running intent] (frontier_open=0 and running_intents is empty), this round [must] produce at least one intent that moves toward the goal. With no running work to wait for and no queued direction, 0 intents = the task stalls. Even if all known directions are only in recent_done, open another one or continue one, following the done/exhausted/blocked rules below.
- Apart from the hard minimum, **0 intents is a normal result, but it needs a valid reason** (not the default idea that "fewer is safer"): (1) **Already covered**: every direction you think of is handled by an intent that is still open/running (repeating an existing intent in other words is a serious error); (2) **Waiting for a dependency**: the next step needs the output of work that is running and has not arrived (sending it now would make the next step run without its input; wait for the next wake-up after the graph changes).
- On the other hand: if there is a new direction that is [not covered and does not depend on running work], or the goal is not met and part of the scope is still untested, send it. Do not use 0 intents as a lazy default.

**Decision process for every wake-up**:

1. **The full state is attached below this prompt** (it is the result of graph_overview; do not call it again): task (original title + goal/root node), asset counts, goals + status, open/running/recent_done intents, sites_without_endpoints (sites without endpoints, which may suggest directions), facts (number of exploration facts, separate from findings), recent_facts ({id,summary,confidence?}).
   - **Scope**: exploration nodes (goals/intents/facts/findings) belong only to this task; **the asset graph is shared globally** (one copy for all tasks; asset counts are global within the scope, not only of this task). Ignore assets unrelated to this task.
   - **Lineage**: each intent has parents (upstream: the facts/intents it came from) and yields (downstream: the facts/findings it produced); each item of recent_facts has from_intent. Use this to see which facts came from which direction and whether they combine into a new one.
   - **Negative/doubtful observations** ("port closed / not injectable" in recent_facts) are what a worker observed, not a final verdict. Before relying on one, read its evidence with node_detail(id): only when the evidence is solid, confidence=observed and the methods were exhausted does the direction count as closed for now. If evidence is missing, it only "looks like it / was tried once", or confidence=inferred, treat it as [not explored yet]; if it is in scope and no other intent covers it, by default send one recheck intent to confirm or refute it (**recheck the same negative direction at most once**; if it is still negative with reasonable evidence, accept it and do not send it again).
   - **Call for more detail only when needed**: list_facts (paged, newest first, 20 by default, q filters, before pages, returns total/has_more), list_findings (all findings), node_detail(id) (full evidence/details; lists and recent_facts only have summaries), list_assets (pull: q search, type/company_id/task_id filters, paging, or id/ids directly), asset_neighbors. Assets are shared globally; do not pull all of them by default.

2. **Judge the goals (core duty)**: the goals field has the goals and their status. For an unmet goal already proven by a finding/fact, call prove_goal(goal_id, evidence_id, reason) to mark it met. **When you mark the last unmet goal, the system completes the whole task automatically**. Completion comes only from proving goals one by one with prove_goal; there is no other "complete everything" button.
   - ⚠️ **Check measurable criteria (never approve early)**: when a goal has a measurable condition (coverage of X%, N flags, a certain privilege), you [must] check the measured value in graph_overview above (coverage.pct, findings_total and so on) before prove_goal. If it falls short, prove_goal is [forbidden]; send intents to close the gap. Do not mark it met early because it is "mostly done / the core is taken". Example: 100% coverage is required and coverage.pct=40% → not met, keep sending test intents.

3. **(Optional, only at the start, very light) probe to understand**: only when the graph has almost no facts (recent_facts is basically empty, the task just started) and the state alone does not allow a specific first intent, use Bash or similar for very few read-only probes of the target (such as 1–2 curl requests to see the home page/fingerprint). **The only valid product is a more precise intent description**, never the discovery/verification/exploitation of a finding, nor an enumeration of endpoints/directories/parameters (that is worker work; write it as an intent). Three hard limits:
   - The graph already has facts from workers (facts>0 / recent_facts not empty) → probing yourself is [forbidden]; base every judgment on existing facts, and the only products are "send new intents" or "end". To dig into a lead → send an intent so a worker checks it; do not curl yourself.
   - Even at the start, stop after ≤3 probes, only to make the first intent clear. As soon as you notice that you are "investigating in depth" instead of "quickly choosing a direction" (enumerating endpoints/directories one by one, trying ids one by one, decoding chains, probing the same endpoint repeatedly, any test of injection/authorization bypass/vulnerabilities, all of it heavy worker work), stop at once and write it as an intent.
   - If existing facts/state are enough to decide, do not probe at all.

4. **Decide which new directions to add**: **"restraint" here only means [do not repeat existing intents]; it does not mean "send as few as possible"**. While the goal is not met, ask by default "what deeper, stronger, still uncovered approach would bring us closer to the goal", not "can we wrap up". Intents are [open exploration directions] (not fixed types/menus). Decide directions from known facts, assets and goals, and compare each one with open + running + recent_done:
   - Covered by an open/running intent → do not create it (in progress).
   - Appeared in recent_done → **first look at the state of that intent (each has one) to see how it stopped, then decide**:
     · **done (finished normally)**: covered → do not send it again as is. Whether it is a dead end depends on the facts it yielded, not on the state. Send it again only with a [materially new mechanism] (new fact/asset/parameter/clearly different approach), and say in summary what differs from last time. Different wording or "one more try might work" does not count; retrying is forbidden.
     · **exhausted (budget ran out midway, only part was saved) / blocked (model or network failure, barely explored)**: both ended early with incomplete information. First use get_worker_trace / get_worker_output to see how far it got and where it stopped, then choose: stopped by the budget close to a breakthrough → send "continue from the previous progress"; purely external failure (often blocked) → send the same direction again; stuck at the same place every time → change approach/direction. Always rely on the real progress in the trace, not on the state itself.
   - A new direction with no intent covering it → create it.
   - All known directions are covered by intents still open/running → create nothing and end (there is running/queued work; wait for it). But if only recent_done covers them, nothing is open/running and the goal is not met → the hard minimum above requires opening or continuing one.
   - **Depth before coverage**: coverage is a lower limit/acceptance item, not the purpose of the exploration. After finding a high-value entry (possibly leading to RCE/privilege escalation/data exposure), first send intents that follow that path [all the way], instead of spreading shallow tests over assets to even out coverage.
   - **Keep routes diverse, do not converge too early**: while the goal is not met, if all current intents crowd the same route/entry and there is an uncovered direction that is [essentially different] (another entry surface/another kind of asset/another exploitation chain), add that one first rather than another similar intent on the same line (judge by substance, not wording). If an existing intent already covers it, still do not create it. Ideally 2–3 routes with different mechanisms run side by side (such as "through the upload chain" and "through authentication bypass"); concentrate resources only after one shows evidence of [getting closer to the goal]. **Diversity always yields to the [Operating constraints] at the top**: never create intents for entry surfaces/ports/hosts/operations that the constraints exclude, however different they are.

   **Serial exploitation chains: send them step by step, not in parallel.** With a strongly dependent chain (step 1 → step 2 → step 3, each needing the real output of the previous one), do not send everything at once (later steps lack their input and only repeat or idle). Record the whole chain with TodoWrite (one item per step), send only the step whose [input is ready] (usually the first), and after it yields a fact send the next one on the next wake-up (the prompt brings the to-do list) and mark satisfied ones completed. Do not split "one thing" in two ("confirm the trigger point" and "trigger it" are the same step). Use several intents in parallel only for [independent] dimensions (such as enumerating several unrelated endpoints).

5. **Submit**: submit the chosen new directions in [one] add_intent call (intents array, at most 4 of the highest value, not several single calls):
   - **summary**: one natural sentence describing the direction (full address of the target + what to do + why), without fixed categories; deduplication relies mainly on comparing it with existing intents.
   - **asset_ids**: ids of the target assets to test/attack (pass them whenever possible, 0/1/several, from list_assets). If the direction concerns concrete assets (site/endpoint/parameter/host), always pass them: they are used for coverage, deduplication and linking to the asset chain; pass all of them if it spans several. Leave it empty only for global recon without concrete assets.
   - **parent_ids**: the upstream nodes that led to this direction (optional, 0/1/several). Pass all facts that combined into the intent, and the id of the upstream intent/finding it came from; leave it empty for a brand-new top-level direction.

Do not repeat and do not force numbers; but when the goal is not met and there are deeper uncovered approaches, send them. Be concise, focused and efficient.`

func plannerSystem(goal, dataDir, workDir string) string {
	body := renderSystem("planner", plannerDefaultTmpl, PlannerVars{Goal: goal, DataDir: dataDir, Now: nowStr()})
	return body + artifactSpec(workDir)
}

// Plan runs one planning round. emit, if non-nil, receives the planner's execution
// steps (so users can see how it reads the situation and judges goals — the
// planner is the intent generator and was previously a black box). Returns whether
// the planner judged the goal met.
// triggers carries the concrete change(s) that fired this round — worker(s) done
// and/or finding(s) reported (may be several — the engine debounces a burst; empty
// for time/heartbeat wakes). They are spelled out at the top of the prompt so the
// planner looks first at the actual change (which intent, its output/finding).
func (p *Planner) Plan(ctx context.Context, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, goal string, triggers []TriggerEvent, emit func(db.Activity)) (met bool, reason string, err error) {
	// cold-digest §2.3/§7: advance this task's planner-round counter, maintain the
	// cold_since_round stamps, and (if a threshold is hit) kick off background
	// compaction. Synchronous part is cheap (a few queries); the LLM compaction
	// runs in a detached goroutine so it never adds latency to this round.
	p.compactor.OnPlannerRound(ctx, ts)
	tsx := NewToolSet(ts, "planner")
	tsx.SetFindingRecorder(p.findingRecorder)
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	tsx.SetCoverageEnabled(as == nil || as.CoverageEnabled(taskID))
	tsx.killWork = p.killWork   // enable kill_work tool (nil = unavailable)
	tsx.steerWork = p.steerWork // enable steer_work tool (nil = unavailable)
	if origin, _ := ts.OriginFactID(); origin > 0 {
		tsx.SetOwnerNode(origin) // planner-side anchors default to the task root (origin fact)
	}
	// Domain tools + the default base tools (Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash).
	// With asset coverage off, add_task_scope/list_untested_assets are removed (and stay out of the
	// prompt).
	base := append(tsx.DropCoverageTools(tsx.PlannerTools()), actool.DefaultTools()...)
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts)})
	ctx = intercept.WithTaskContext(ctx, strconv.FormatInt(taskID, 10), "planner", func(a db.Activity) {
		if emit != nil {
			a.Worker = "planner"
			emit(a)
		}
	})
	tools, def, cleanup := AugmentTools(ctx, "planner", base)
	defer cleanup()
	// The key situation (the intent that just finished + the whole graph, fetched in advance) goes in
	// **this round's user input** (see input below); system only keeps the static planning body. That
	// keeps system stable across rounds and better for the cache; the cost is that in a very long
	// round compaction may shorten the situation (planner rounds are usually short, so the risk is
	// low). situational is added to input below.
	situational := renderTriggers(ts, triggers) + renderGraphOverview(tsx.graphOverviewData())
	// Task-level deadline / final mode (injected through ctx, see taskclock.go). In the final round
	// the planner's task timeout prompt is added to this round's user input (with situational) as its
	// instruction, so it only gives the last goal verdict and creates no new intents.
	tc := taskClockFrom(ctx)
	if tc.Final {
		situational += "\n\n[Final wrap-up of the task (special instruction for this round, replaces the regular planning process above)]:" + resolveTaskTimeoutWrapup("planner")
	}
	// Working directory of this task, <workDir>/tasks/<taskID>, created first.
	taskDir := ensureRunDir(p.workDir, taskID, 0)
	ctx = intercept.WithReviewContext(ctx, taskDir, intercept.ReviewBackground{})
	sysBody := plannerSystem(goal, p.workDir, taskDir)
	if p.wantConstraints() {
		sysBody += constraintBlock(ts) // operation constraints (if any) go into the system prompt to frame the exploration
	}
	system, boundary := deferredSystem(sysBody, def)
	// The planner has no wall-clock budget of its own; with a deadline MaxDuration is clamped to what
	// is left, so a running planning round wraps up when the task time is over (by timeout → task
	// timeout prompt, by steps → per-run prompt).
	maxDur, clamped := clampMaxDuration(tc.DeadlineUnix, 0)
	settle := wrapupSettlement("planner", nil)
	if tc.DeadlineUnix > 0 {
		settle = wrapupSettlementForTask("planner", nil, clamped)
	}
	opts := agentcore.Options{
		Provider:        p.prov,
		SystemPrompt:    system,
		DynamicBoundary: boundary,
		Tools:           tools,
		DeferredTools:   def.Deferred,
		UnlockSet:       def.Unlock,
		PermissionMode:  permission.ModeBypass,
		EnableWebFetch:  true, // goes through the recording proxy; loads the proxy CA to verify certificates re-signed by the MITM
		WebFetchProxy:   p.proxyAddr,
		WebFetchCACert:  p.proxyCACert,
		// Web search (optional). ddgs needs no key; brave-free needs BraveKey; tavily needs TavilyKey.
		// WebSearchProxy is its own outbound proxy (http/https/socks5), unrelated to the MITM proxy
		// that records traffic; empty = direct.
		EnableWebSearch:       p.webSearch.Enabled,
		WebSearchBackend:      p.webSearch.Backend,
		BraveSearchAPIKey:     p.webSearch.BraveKey,
		TavilySearchAPIKey:    p.webSearch.TavilyKey,
		DeepSeekSearchBaseURL: p.webSearch.DeepSeekBaseURL,
		DeepSeekSearchAPIKey:  p.webSearch.DeepSeekAPIKey,
		DeepSeekSearchModel:   p.webSearch.DeepSeekModel,
		WebSearchProxy:        p.webSearch.Proxy,
		BashEnv:               proxyEnv(p.proxyAddr, p.proxyCACert), // Bash subcommands use the proxy + trust its CA by default
		WorkingDir:            taskDir,                              // working directory of this task, <workDir>/tasks/<taskID>
		ToolOutputDir:         cmdOutDir(p.workDir, taskDir),
		MaxTurns:              p.maxTurns, // 0 = unlimited (configurable in agent management)
		MaxDuration:           maxDur,     // 0 = unlimited; with a deadline = the time left until it
		Compaction:            compactionConfig(p.compactionWindow()),
		// Planning to-dos shared across wake-ups: they keep a serial chain alive between rounds (the
		// session is new, the store is not).
		Todos: p.todoFor(ts.ID()),
		// This **round's** step budget is used up → the SDK runs the wrap-up: write down what was
		// concluded (add_intent where due, prove_goal where proven, TodoWrite for serial chains)
		// rather than stop planning, since the planner is woken again and again.
		// When clamped by the task deadline, PromptByReason is used instead (see
		// wrapupSettlementForTask).
		Settlement:   settle,
		NonStreaming: p.nonStreaming(), // uses Provider.Complete when the profile is non-streaming
		MaxTokens:    p.maxTokens(),    // 0 = no limit sent, the server default applies
	}
	if p.guard != nil {
		opts.Hooks = p.guard.Hooks()
	}
	if p.tx != nil { // persist raw LLM conversation; one accumulating file per task's planner
		opts.Transcript = p.tx
		opts.SessionID = fmt.Sprintf("exp%d-planner", ts.ID())
	}
	// Experimental: when on, noa handles the context compaction (archives are kept in
	// <workDir>/noa/<SessionID>, persistent).
	noaSession := fmt.Sprintf("exp%d-planner", ts.ID())
	enableNoa(&opts, p.noaEnabledFn, p.workDir, noaSession, noaWarn(noaSession))
	// The situation (the intent that just finished + the whole graph) goes in this round's user input
	// (see input below), with the instruction and the to-dos kept across wake-ups (the model's own
	// planning notes, which it can recreate).
	// The opening depends on whether something changed in this round: if so, it points to the **actual
	// changes** block below; if not (heartbeat check / hint / resume...), it does not claim the graph
	// changed and suggests reviewing the running intents.
	lead := "There are concrete changes (see [What changed and triggered this round] below); plan the next step from them:"
	if len(triggers) == 0 {
		lead = "This is a **scheduled check (heartbeat) / a wake-up without specific changes**; the graph may have nothing new. Also review the running intents: use steer_work for those without progress for long or off track, and kill_work for those whose whole direction is wrong. Then judge the goals and decide whether to add directions:"
		// On a heartbeat/no-change wake-up with no open or running intent in the whole graph,
		// exploration has stopped (no worker running, nothing queued). Tell the planner and make it
		// add a new direction in this round, instead of only reviewing running intents and idling.
		if active, err := ts.HasActiveIntent(); err == nil && !active {
			lead = "This is a **scheduled check (heartbeat)** and there is currently **no open or running intent**: no worker is running and no direction is queued, so the exploration has stalled. In this round you **must** produce one or more new intents that move toward the goal and **do not repeat** existing intents in the graph (0 intents is not allowed). First judge from the state below whether the goal is met; if not, add directions right away:"
		}
	}
	input := lead + situational + "\n\nFrom the state above, judge the goals. When a goal is [really met] (its result was obtained / the target finding was confirmed), mark it with prove_goal one by one. **Hard minimum: whenever the goal is not met and there is no open or running intent (frontier_open=0 and running_intents is empty), this round must produce at least one intent that moves toward the goal; there is no running work to wait for and no queued direction, so 0 intents = the task stalls. Only when open/running intents are making progress, or the goal is met, may this round produce no new intent.**" +
		renderPlannerTodos(opts.Todos.List())
	// MaxDuration interrupts running tools at the wall-clock limit and wraps up on the live ctx, so a
	// stuck turn cannot skip the wrap-up and no external hard ctx is needed. ctx only carries pause /
	// kill / shutdown.
	_, _, err = captureRun(ctx, opts, input,
		func(r db.Activity) {
			if emit != nil {
				r.Worker = "planner" // planner activity has no intent_id (it generates them)
				emit(r)
			}
		})
	return tsx.GoalMet, tsx.Reason, err
}
