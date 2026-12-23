package agent

import (
	"context"
	"encoding/json"

	actool "github.com/Autumn-27/norma/tool"
)

// This file turns the built-in tools from pure code into a catalog that can be listed and overridden
// by the DB:
//   - BuiltinToolSeeds(): expands the built-in tool sets of the agents into seed records (key +
//     description + parameter schema + agents bound by default), seeded idempotently into the tools
//     table at startup.
//   - the ToolResolve hook: at runtime, applies the DB rows to the assembled tools (filter by agent +
//     override description/schema + inject parameter defaults). key/handler stay in the code; the DB
//     only changes text and defaults.
// The handler (what Call does) always comes from the code; the DB can only change the description the
// model sees and the default inputs.

// ToolSeed is a snapshot of a built-in tool that can be seeded: key is CoreTool.Name() (tied to the
// handler, read-only in the UI), Desc/Schema come from the tool definition, and Agents are those the
// code gives it to by default.
type ToolSeed struct {
	Key    string         // = CoreTool.Name(), primary key, cannot change
	Desc   string         // top-level description (can be overridden in the UI)
	Schema map[string]any // parameter JSON-Schema (read-only structure; description/default editable in the UI)
	Agents []string       // agent keys bound by default (worker/planner/mainagent)
}

// builtinToolsByAgent builds the domain tools of each agent with a read-only empty ToolSet (nil
// stores). Tool constructors only put a closure in the Spec and do not touch the store, so nil is
// safe: the tools are only used here to read Name()/Description()/InputSchema() and are never called.
//
// The SDK's general tools actool.DefaultTools() (Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash) are
// **left out** on purpose: every agent always has them, there is no binding to choose, and most of
// their documentation is in Prompt() (this table only covers Description(), so an override would be
// half applied and misleading). Not seeded → no DB row → ToolResolve lets them through unchanged. Only
// the platform's own domain tools are managed in the table.
func builtinToolsByAgent() map[string][]actool.CoreTool {
	ts := NewToolSet(nil, "")
	return map[string][]actool.CoreTool{
		"mainagent": ts.MainAgentTools(),
		"planner":   ts.PlannerTools(),
		"worker":    ts.WorkerTools(),
		// goals (the decomposer) is bound to set_goals + set_constraints by default: it uses them to
		// store the goals and the operation constraints it extracts. The same managed tools as
		// mainagent; description/schema and binding are editable in the web.
		"goals": {ts.setGoals(), ts.setConstraints()},
		// auto is bound to finding report + asset tools by default; other domain tools can be checked
		// in the UI.
		// New databases get this from the seed; old ones from seedAutoDefaultBindings.
		"auto": {ts.addFinding(), ts.insertAssets(), ts.addCompanyScope(), ts.listAssets(), ts.listCompanies()},
		// pentest (the solo pentest agent) is bound by default to: list assets / insert assets /
		// report a finding / list findings / list companies.
		// New databases get this from the seed; old ones from seedPentestDefaultBindings.
		"pentest": {ts.listAssets(), ts.insertAssets(), ts.addFinding(), ts.listFindings(), ts.listCompanies()},
	}
}

// defaultUnbound: these system tools are in the catalog as usual (visible in the web, can be bound by
// hand) but **bound to no agent** by default; ToolResolve drops a tool with an empty binding for every
// agent, so it is opt-in.
// They stay in some agent's base set (such as goal_met in PlannerTools) so that the seed can build
// them for desc/schema, and so that a manual binding finds them in base at runtime.
//
// goal_met: declares the **whole task complete** at once, bypassing prove_goal one by one. That is
// heavy, prone to misjudgment, and duplicates "prove_goal on the last goal → automatic completion", so
// no agent gets it by default; bind it by hand when needed.
var defaultUnbound = map[string]bool{"goal_met": true}

// BuiltinToolSeeds merges the built-in tools of all agents into one seed list: tools with the same
// name (list_assets is in several agents) become one entry with the union of Agents; those in
// defaultUnbound get an empty binding.
func BuiltinToolSeeds() []ToolSeed {
	byAgent := builtinToolsByAgent()
	order := []string{"mainagent", "goals", "planner", "worker", "auto", "pentest"}

	type acc struct {
		tool   actool.CoreTool
		agents []string
	}
	m := map[string]*acc{}
	var keys []string
	for _, ak := range order {
		for _, t := range byAgent[ak] {
			a, ok := m[t.Name()]
			if !ok {
				a = &acc{tool: t}
				m[t.Name()] = a
				keys = append(keys, t.Name())
			}
			a.agents = append(a.agents, ak)
		}
	}

	out := make([]ToolSeed, 0, len(keys))
	for _, k := range keys {
		a := m[k]
		agents := a.agents
		if defaultUnbound[k] {
			agents = []string{} // in the catalog and bindable by hand, but given to no agent by default (stores [] and not null, like the others)
		}
		out = append(out, ToolSeed{
			Key:    k,
			Desc:   a.tool.Description(),
			Schema: a.tool.InputSchema(),
			Agents: agents,
		})
	}
	return out
}

// ToolResolve, if set, post-processes an agent's fully-assembled tool list against
// the DB tools table: it drops tools not bound to this agent (or globally disabled)
// and wraps the rest so the model sees the DB-overridden description/schema and
// default inputs get injected. Tools with no matching DB row (MCP/skill/host tools like
// traffic) pass through untouched. nil = tools unchanged. Wired in server/assembly.go.
var ToolResolve func(ctx context.Context, agentKey string, tools []actool.CoreTool) []actool.CoreTool

// DecorateTool wraps t so Description()/InputSchema() report the DB overrides and
// Call() injects scalar parameter defaults (from schema's "default" props) whenever
// the model omitted them. Name/Prompt/permission/scheduler flags delegate to t, so
// the tool's identity and handler are unchanged. Empty desc/schema fall back to t's.
func DecorateTool(t actool.CoreTool, desc string, schema map[string]any) actool.CoreTool {
	if desc == "" {
		desc = t.Description()
	}
	if len(schema) == 0 {
		schema = t.InputSchema()
	}
	return &overriddenTool{CoreTool: t, desc: desc, schema: schema}
}

// overriddenTool is a CoreTool decorator: it embeds the original (so all behavioral
// methods — Prompt/IsReadOnly/IsConcurrencySafe/CheckPermissions/Name — delegate)
// and overrides only the model-facing description/schema plus default injection.
type overriddenTool struct {
	actool.CoreTool
	desc   string
	schema map[string]any
}

func (o *overriddenTool) Description() string         { return o.desc }
func (o *overriddenTool) InputSchema() map[string]any { return o.schema }

func (o *overriddenTool) Call(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	return o.CoreTool.Call(ctx, injectDefaults(in, o.schema), tc)
}

// injectDefaults fills scalar parameter defaults declared in the (possibly edited)
// schema into the input JSON whenever the model omitted the field or left it empty/
// null. Structure (names/types/required) is untouched — only default values are merged in.
func injectDefaults(in json.RawMessage, schema map[string]any) json.RawMessage {
	defs := scalarDefaults(schema)
	if len(defs) == 0 {
		return in
	}
	m := map[string]json.RawMessage{}
	if len(in) > 0 {
		if err := json.Unmarshal(in, &m); err != nil {
			return in // non-object input: don't touch it
		}
	}
	changed := false
	for k, dv := range defs {
		if cur, ok := m[k]; !ok || isEmptyJSON(cur) {
			m[k] = dv
			changed = true
		}
	}
	if !changed {
		return in
	}
	b, err := json.Marshal(m)
	if err != nil {
		return in
	}
	return b
}

// scalarDefaults extracts properties[k]["default"] for scalar params (string/
// integer/number/boolean). Array/object defaults are skipped: merging them is
// ambiguous and not worth the surprise.
func scalarDefaults(schema map[string]any) map[string]json.RawMessage {
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return nil
	}
	out := map[string]json.RawMessage{}
	for name, raw := range props {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		dv, ok := p["default"]
		if !ok || dv == nil {
			continue
		}
		switch p["type"] {
		case "string", "integer", "number", "boolean":
			if b, err := json.Marshal(dv); err == nil {
				out[name] = b
			}
		}
	}
	return out
}

func isEmptyJSON(raw json.RawMessage) bool {
	s := string(raw)
	return s == "null" || s == `""`
}
