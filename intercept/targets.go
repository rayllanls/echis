package intercept

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// commandTools run whatever text they receive; every argument is searched for targets. For the other
// tools only the arguments that name a target count: a report may mention a blocked host, and removing
// one from the asset store (delete_assets_by_host) must work.
var commandTools = map[string]bool{"Bash": true, "shell_open": true, "shell_send": true, "WebFetch": true}

var targetArguments = []string{"url", "target"}

// MatchTargets applies the asset blocking rules (global and of the task in ctx), and to commands also the allowlist of the task, to the targets written
// in a tool call. A failure to read the rules blocks the call.
func (i *Interceptor) MatchTargets(ctx context.Context, tool string, input []byte) (Decision, bool) {
	text := targetText(tool, input)
	if text == "" {
		return Decision{}, false
	}
	id, _ := taskInfoFromCtx(ctx)
	taskID, _ := strconv.ParseInt(id, 10, 64)
	reason, err := i.db.Assets().CheckCommandTargets(taskID, text, commandTools[tool] && tool != "WebFetch")
	if err != nil {
		reason = "The asset rules could not be read, so the call was not allowed: " + err.Error()
	}
	return Decision{Action: "deny", Message: reason}, reason != ""
}

func targetText(tool string, input []byte) string {
	var args map[string]any
	if json.Unmarshal(input, &args) != nil {
		if commandTools[tool] {
			return string(input)
		}
		return ""
	}
	var parts []string
	if commandTools[tool] {
		for _, v := range args {
			if s, ok := v.(string); ok {
				parts = append(parts, s)
			}
		}
	} else {
		for _, k := range targetArguments {
			if s, ok := args[k].(string); ok {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n")
}
