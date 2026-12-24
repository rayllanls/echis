package agent

import (
	"context"

	"github.com/rayllanls/echis/db"
)

// FindingRecorder is injected by the host; agents never synthesize or copy
// evidence bodies themselves. Its implementation owns the atomic write.
type FindingRecorder interface {
	Record(context.Context, db.RecordFindingInput, []db.TrafficRef) (*db.RecordedFinding, error)
}

// Tool-use guidance is appended without replacing the user's editable prompt.
// It does not require capture or claim that unavailable traffic tools exist.
const findingTrafficGuidance = "\n\n**Traffic evidence for findings (optional)**: when you report with report_finding and already have HTTP requests/responses that you viewed and confirmed to support the finding, bind their real IDs with traffic_refs in reproduction order. Domain and time only help to pick candidates; they do not prove a link. For non-HTTP findings such as TCP, or when nothing was captured or matches exactly, omit it or pass [], keep command output, logs or other verifiable evidence in evidence, and preferably say why nothing was bound. Do not guess IDs, and do not probe again only to obtain a packet."

func (t *ToolSet) SetFindingRecorder(r FindingRecorder)   { t.findingRecorder = r }
func (w *Worker) SetFindingRecorder(r FindingRecorder)    { w.findingRecorder = r }
func (p *Planner) SetFindingRecorder(r FindingRecorder)   { p.findingRecorder = r }
func (m *MainAgent) SetFindingRecorder(r FindingRecorder) { m.findingRecorder = r }
