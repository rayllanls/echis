package notify

import "github.com/Autumn-27/artex/locale"

// Snapshot is the contract of the JSONB column notification_events.snapshot. The writer is the finding
// transaction in the db layer; the readers are the delivery engine and the filter matching in the
// server layer. It is defined here because it is the payload of the notification domain: db only
// serializes it and does not know what the fields mean.
//
// Finding fields are stored redundantly instead of queried when rendering because a finding may be
// renamed, re-rated or change status later, and the push must reflect the conclusion **at that
// moment**; a later lookup could show a misleading "low". Fan-out and rendering also avoid joining
// findings/tasks/assets.
type Snapshot struct {
	// Event kind: finding_created / finding_status_changed
	Kind      string  `json:"kind"`
	FindingID int64   `json:"finding_id"`
	TaskID    int64   `json:"task_id"`
	VulnClass string  `json:"vulnclass"`
	Name      string  `json:"name"`
	Severity  string  `json:"severity"`
	Summary   string  `json:"summary"`
	AssetIDs  []int64 `json:"asset_ids"`
	// Only set when kind=finding_status_changed.
	FromStatus string `json:"from_status,omitempty"`
	ToStatus   string `json:"to_status,omitempty"`
}

// Item is one finding to push, ready for a channel to render.
type Item struct {
	FindingID int64
	Name      string
	VulnClass string
	Severity  string
	Summary   string
	// Assets holds the resolved display names (domain/IP etc.). The server layer fills it, since this
	// package does not touch the database.
	Assets []string
	// DetailURL links to the finding; empty when public_base_url is not set, and then left out.
	DetailURL string
	// Only for status change events; when both are set it renders as "Pending → Fixed".
	FromStatus string
	ToStatus   string
}

// IsStatusChange reports whether the item is a status change event.
func (i Item) IsStatusChange() bool { return i.FromStatus != "" || i.ToStatus != "" }

// Title returns the display title: the name given by a person first, then vulnclass, and a placeholder
// when both are empty. It never returns an empty title.
func (i Item) Title() string {
	if i.Name != "" {
		return i.Name
	}
	if i.VulnClass != "" {
		return i.VulnClass
	}
	return locale.T("(unnamed finding)")
}

// Message is the full content of one send.
type Message struct {
	// Length 1 for a single push; the whole batch for a digest.
	// An empty slice is invalid: the caller must provide at least one.
	Items []Item
	// Batch=true renders it as a digest (another title, with the time window and the count).
	Batch bool
	// WindowMinutes is the digest period (minutes), only used with Batch=true for "in the last N
	// minutes".
	// It is passed in from the config instead of computing time.Since when rendering, which keeps
	// rendering deterministic and testable.
	WindowMinutes int
	// HomeURL is the platform address (global public_base_url); empty = no link to the platform.
	HomeURL string
}
