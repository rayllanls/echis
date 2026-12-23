// Package notify implements the channel adapters that push findings to IM / email.
//
// Layering: this is a **leaf package** that depends only on the standard library. It knows neither the
// database nor the server. The channel config comes in as map[string]any (the JSONB column
// notification_channels.config) and the content as Message. That way the error-prone parts
// (signatures, UTF-8 truncation, filter matching) can be unit tested without PostgreSQL, and the host
// only orchestrates in server.
//
// Concurrency: a Channel implementation must be **stateless**. One instance is used concurrently by
// several channel configs (even several bots of one kind); credentials always come from cfg, and
// nothing such as a webhook URL may be cached in its fields.
package notify

import "github.com/Autumn-27/artex/locale"

// Channel kinds. They are also the valid values of notification_channels.kind, checked by the server
// with an allowlist (as with findings.status, no DB CHECK, so channels are easy to add).
const (
	KindDingTalk = "dingtalk" // DingTalk custom bot
	KindFeishu   = "feishu"   // Feishu (and Lark) custom bot
	KindWeCom    = "wecom"    // WeCom group bot
	KindWebhook  = "webhook"  // generic Webhook: custom method/headers/JSON template
	KindTelegram = "telegram" // Telegram Bot API
	KindEmail    = "email"    // email by SMTP
)

// Event kinds, for notification_events.kind.
const (
	EventFindingCreated       = "finding_created"
	EventFindingStatusChanged = "finding_status_changed"
)

// InitKind is the fallback for an empty kind in the config.
const InitKind = KindDingTalk

// severityRank maps severities to comparable numbers. An unknown one returns 0 and is stopped by any
// min_severity: when in doubt no push, to avoid noise.
var severityRank = map[string]int{
	"low":      1,
	"medium":   2,
	"high":     3,
	"critical": 4,
}

// SeverityRank returns the rank of a severity; 0 when unknown.
func SeverityRank(severity string) int { return severityRank[severity] }

// SeverityLabel returns the severity name with an emoji, for message titles and card colors.
// An unknown severity is shown as is.
func SeverityLabel(severity string) string {
	switch severity {
	case "critical":
		return locale.T("🔴 Critical")
	case "high":
		return locale.T("🟠 High")
	case "medium":
		return locale.T("🟡 Medium")
	case "low":
		return locale.T("🔵 Low")
	default:
		return severity
	}
}

// StatusLabel returns the readable name of a status, for status change messages.
func StatusLabel(status string) string {
	switch status {
	case "pending":
		return locale.T("Open")
	case "in_progress":
		return locale.T("In progress")
	case "confirmed":
		return locale.T("Confirmed")
	case "resolved":
		return locale.T("Handled")
	case "fixed":
		return locale.T("Fixed")
	case "false_positive":
		return locale.T("False positive")
	case "ignored":
		return locale.T("Ignored")
	case "duplicate":
		return locale.T("Duplicate")
	case "risk_accepted":
		return locale.T("Risk accepted")
	default:
		return status
	}
}

// AtLeast reports whether severity reaches min. An empty min = no threshold, always true.
// An unknown severity ranks 0 and is refused by any min (see severityRank).
func AtLeast(severity, min string) bool {
	if min == "" {
		return true
	}
	return SeverityRank(severity) >= SeverityRank(min)
}
