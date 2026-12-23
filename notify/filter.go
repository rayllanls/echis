package notify

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Filter is the contract of the JSONB column notification_channels.filter: the filter of a channel
// instance.
// Every field is optional and missing means "no filter", which is also how a malformed config is
// handled, see ParseFilter.
type Filter struct {
	// MinSeverity is the minimum severity (low/medium/high/critical), empty = no threshold.
	MinSeverity string `json:"min_severity"`
	// An empty TaskIDs / AssetIDs means no limit; otherwise the event must intersect with it.
	TaskIDs  []int64 `json:"task_ids"`
	AssetIDs []int64 `json:"asset_ids"`
	// An empty VulnClassInclude accepts everything; otherwise vulnclass must contain one of the
	// keywords.
	// Any keyword of VulnClassExclude excludes (exclusion wins).
	// Matching is a case-insensitive substring, safer than regex: a wrong regex cannot silently
	// disable the channel.
	VulnClassInclude []string `json:"vulnclass_include"`
	VulnClassExclude []string `json:"vulnclass_exclude"`
	// OnStatusChange decides whether the channel gets status change events (only meaningful in
	// realtime mode).
	OnStatusChange bool `json:"on_status_change"`
}

// ParseFilter parses the filter config of a channel.
//
// **It never returns an error**, on purpose: a malformed filter becomes the zero Filter (= no filter =
// everything matches), because for a vulnerability notification system **one push too many is far
// better than silently missing a high-severity one**. Turning a parse failure into "no push" would
// give the user a channel that looks configured and sends nothing, the worst way to fail.
func ParseFilter(raw []byte) Filter {
	var f Filter
	if len(raw) == 0 {
		return f
	}
	// On a parse failure f stays at its zero value, i.e. no filter.
	_ = json.Unmarshal(raw, &f)
	return f
}

// ValidMinSeverity reports whether s is a valid threshold (empty = no threshold).
func ValidMinSeverity(s string) bool {
	if s == "" {
		return true
	}
	_, ok := severityRank[s]
	return ok
}

// Validate checks the filter fields that accept **only certain values**, when a channel is saved.
//
// Why on write: for an unknown threshold Match evaluates `rank >= 0`, which is always true, so one
// typo in min_severity ("hgih") **silently disables** the filter and pushes everything. That agrees
// with "better too many than too few" (nothing is missed), but the user believes pushes are filtered
// while every finding floods the group, with no sign of the mistake. Such silent degradation belongs
// at the entrance.
//
// Validate is only for the **write** path. Reads keep the lenient semantics of ParseFilter, so a bad
// value already stored does not make the channel unreadable.
func (f Filter) Validate() error {
	if !ValidMinSeverity(f.MinSeverity) {
		return fmt.Errorf("Invalid minimum level %q; use low / medium / high / critical, or leave it empty for no limit", f.MinSeverity)
	}
	return nil
}

// Match decides whether an event should go to a channel with this filter.
//
// **It never returns an error**, for the same reason as ParseFilter: any internal problem counts as a
// match.
// Order: event kind → severity threshold → task/asset scope → vulnerability class keywords.
func Match(f Filter, s Snapshot) bool {
	// Status change events only go to channels that turned them on. Off by default: most people expect
	// "push" to mean a new finding, not a log of every transition.
	if s.Kind == EventFindingStatusChanged && !f.OnStatusChange {
		return false
	}
	if !AtLeast(s.Severity, f.MinSeverity) {
		return false
	}
	if len(f.TaskIDs) > 0 && !slices.Contains(f.TaskIDs, s.TaskID) {
		return false
	}
	if len(f.AssetIDs) > 0 && !intersectsInt(f.AssetIDs, s.AssetIDs) {
		return false
	}
	// Exclusion first: one excluded keyword is enough, even if the include list matches too.
	if len(f.VulnClassExclude) > 0 && containsAnyFold(s.VulnClass, f.VulnClassExclude) {
		return false
	}
	if len(f.VulnClassInclude) > 0 && !containsAnyFold(s.VulnClass, f.VulnClassInclude) {
		return false
	}
	return true
}

func intersectsInt(a, b []int64) bool {
	// A linear scan is enough for small sets: both sides are "a few dozen checked by hand", and a map
	// would cost more than it saves.
	for _, v := range b {
		if slices.Contains(a, v) {
			return true
		}
	}
	return false
}

// containsAnyFold reports whether s contains any of keywords (case-insensitive).
func containsAnyFold(s string, keywords []string) bool {
	lower := strings.ToLower(s)
	for _, kw := range keywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}
