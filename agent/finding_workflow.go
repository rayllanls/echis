package agent

import (
	"encoding/json"
	"fmt"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

const findingIDGuidance = "\n\n**Finding numbers**: finding_id is the ID of the independent finding record; finding_node_id is the ID of the exploration node. The id in list_findings / list_task_findings / node_detail / get_task_node_detail is still the exploration node ID; read the record number from finding_id in the same result. get_finding_traffic / bind_finding_traffic use the independent finding_id. The finding_id parameter of the older update_finding_report still takes finding_node_id. Do not use the number in the first line of report_finding with the evidence tools, and do not guess other numbers after a wrong ID error."

// The server supplies the persisted setting. A missing setting/host is off.
// Consulted at assembly and again on writes so an already-running session
// cannot keep binding after the user switches the feature off.
var FindingTrafficBindingEnabled func() bool

func findingTrafficBindingEnabled() bool {
	return FindingTrafficBindingEnabled != nil && FindingTrafficBindingEnabled()
}

// Applied after ToolResolve: user descriptions and prompts remain intact, while
// all actual reporters (including Planner and custom chat agents) see the same
// API contract. Disabled/unbound tools are never reintroduced here.
func findingWorkflowTools(agentKey string, tools []actool.CoreTool) ([]actool.CoreTool, string) {
	if !findingTrafficBindingEnabled() {
		out := make([]actool.CoreTool, 0, len(tools))
		for _, tool := range tools {
			if tool.Name() == "bind_finding_traffic" {
				continue
			}
			if agentKey == "reporter" && (tool.Name() == "traffic_search" || tool.Name() == "traffic_get" || tool.Name() == "traffic_blob") {
				continue
			}
			switch tool.Name() {
			case "report_finding", "add_hint", "add_task_hint":
				// Work on a copy: toggling back on must restore the original schema.
				raw, _ := json.Marshal(tool.InputSchema())
				var schema map[string]any
				if json.Unmarshal(raw, &schema) == nil {
					stripTrafficParameters(schema)
					tool = DecorateTool(tool, tool.Description(), schema)
				}
			}
			out = append(out, tool)
		}
		return out, ""
	}
	out := append([]actool.CoreTool(nil), tools...)
	has := map[string]bool{}
	for i, tool := range out {
		has[tool.Name()] = true
		note := ""
		switch tool.Name() {
		case "report_finding":
			note = "\nBy default the report Agent checks and binds traffic before writing the report. Whoever reports a finding keeps the verification commands, key output, existing real traffic IDs and their purpose in evidence, so the report Agent can check them against the run; do not look for extra packets only to bind them. Immediate binding still works: traffic_refs or evidence_hint_id can submit verified references, and the latter reads the structured references of the given hint of this task; if any of them is invalid the whole report fails. TCP or no packets do not need these optional parameters. The returned finding_id and finding_node_id are the independent record and the exploration node."
		case "add_hint", "add_task_hint":
			note = "\nWhen handing over a confirmed finding, keep the ID, purpose, note and order of verified traffic in traffic_refs of the matching hint (top level for a single hint, in the matching hints element for a batch), and say in text which finding it proves. Do not hand over only the text and drop existing traffic references. Unverified candidates must not be passed on as evidence."
		case "get_finding_traffic", "bind_finding_traffic", "list_findings", "list_task_findings", "node_detail", "get_task_node_detail", "update_finding_report":
			note = findingIDGuidance
		}
		if note != "" {
			out[i] = DecorateTool(tool, tool.Description()+note, tool.InputSchema())
		}
	}
	guidance := ""
	if has["report_finding"] || has["add_task_hint"] || has["add_hint"] {
		guidance = "\n\n**Traffic evidence handover (optional)**: by default the report Agent binds traffic after the finding is saved and before writing the report. Whoever reports should keep the verification commands, key output, existing real traffic IDs and their purpose in evidence, and pass intent_id inside a task so the report Agent can trace it; do not look for extra packets only to bind them. When Auto / Planner reports on behalf of someone, do not drop references that the executor already has. add_hint / add_task_hint can hand over traffic_refs; immediate binding through traffic_refs / evidence_hint_id of report_finding still works. With TCP or no packets, report normally; do not guess IDs and do not probe again only to obtain a packet."
		if has["add_task_hint"] && !has["add_hint"] {
			guidance += "\nA platform chat without task context does not call report_finding directly: hand the finding over to the matching existing task with add_task_hint, let the task Agent record it, and check the result with list_task_findings."
		}
		if has["prove_goal"] || has["goal_met"] {
			guidance += "\nBefore deciding that a goal is complete, finish reporting or handing over the evidence you already have. Do not end the task or cancel a Worker just because the text of the finding is recorded while the evidence handover is unfinished. Without packets, there is no need to wait or force a capture."
		}
	}
	if has["update_finding_report"] && has["bind_finding_traffic"] && has["get_finding_traffic"] {
		guidance += "\n\n**Link traffic before the report (on)**: you check and bind the traffic of the finding that triggered this run, then write the report. First get the exact finding_id and finding_node_id from the JSON returned by report_finding or from get_task_node_detail / list_task_findings. Read the finding details, the run of the related intent and the existing evidence list, and prefer the real IDs handed over by the reporter. If the verification was over HTTP and the traffic tools are available, use traffic_search to pick candidates and traffic_get to confirm one by one that the request/response really supports this finding; domain and time only filter candidates and do not prove ownership. Bind the confirmed evidence in reproduction order with bind_finding_traffic(finding_id, traffic_refs), choosing baseline / proof / verification / supporting and describing the purpose. Only work on this finding; do not create it again or probe the target again. After binding, call get_finding_traffic again to get the latest version, read the bodies you need, and pass the version you actually read as evidence_version to update_finding_report (whose finding_id parameter still takes finding_node_id). Existing bindings do not need to be added again. For TCP, no capture, unavailable tools or no exact match, skip the binding, write the report from text/command evidence and say why; never guess just to have some traffic. If binding fails, do not claim success; keep the existing evidence and say in the report why nothing was bound."
	}
	if guidance != "" || has["get_finding_traffic"] || has["update_finding_report"] {
		guidance += findingIDGuidance
	}
	return out, guidance
}

func stripTrafficParameters(schema map[string]any) {
	props, _ := schema["properties"].(map[string]any)
	delete(props, "traffic_refs")
	delete(props, "evidence_hint_id")
	if required, ok := schema["required"].([]any); ok {
		kept := required[:0]
		for _, key := range required {
			if key != "traffic_refs" && key != "evidence_hint_id" {
				kept = append(kept, key)
			}
		}
		schema["required"] = kept
	}
	if hints, ok := props["hints"].(map[string]any); ok {
		if items, ok := hints["items"].(map[string]any); ok {
			stripTrafficParameters(items)
		}
	}
}

// HintTrafficSchema is shared by the task-local and cross-task hint tools.
func HintTrafficSchema() map[string]any {
	return map[string]any{"type": "array", "description": "Optional: verified traffic references for the specific finding in this hint, in order; after the handover report_finding can pass evidence_hint_id to carry them.", "items": obj(map[string]any{"traffic_id": str("Real traffic ID"), "role": str("baseline / proof / verification / supporting"), "note": str("What this traffic supports")}, "traffic_id")}
}

func (t *ToolSet) findingRefsFromHint(hintID int64, explicit []db.TrafficRef) ([]db.TrafficRef, error) {
	if hintID <= 0 {
		return db.NormalizeTrafficRefs(explicit)
	}
	n, err := t.ts.GetNode(hintID) // local store only: inherited hints cannot supply evidence
	if err != nil {
		return nil, err
	}
	if n == nil || n.Kind != db.KindHint {
		return nil, fmt.Errorf("evidence_hint_id=%d must be a hint node of this task (inherited hints cannot be used for binding)", hintID)
	}
	var payload struct {
		Refs []db.TrafficRef `json:"traffic_refs"`
	}
	if err := json.Unmarshal(n.Payload, &payload); err != nil {
		return nil, err
	}
	return db.NormalizeTrafficRefs(append(append([]db.TrafficRef{}, explicit...), payload.Refs...))
}
