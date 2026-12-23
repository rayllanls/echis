package agent

import (
	"log"
	"path/filepath"

	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/noaadapter"
)

// noaWarn returns a diagnostics sink tagging non-fatal noa messages with the
// session, routed through the package logger (agents have no per-instance one).
func noaWarn(session string) func(string) {
	return func(msg string) { log.Printf("[noa] %s: %s", session, msg) }
}

// noa is the "model-driven context compaction" introduced in norma v0.4.0, an experimental feature the
// user turns on in the system settings. It excludes the built-in compaction: noaadapter.Enable is the
// only entry and installs the context manager (Compactor), the Compress tool and three permanent
// prompt segments; without it noa is off and the built-in compaction works as usual. The noaEnabledFn
// injected into each agent resolves the switch once per run, so a change only affects runs started
// afterwards, without rebuilding agents.

// enableNoa connects noa to opts when the resolver reports it is on. archiveRoot is the persistent
// base directory of the compressed originals (the global workDir, so every agent uses <workDir>/noa
// instead of the task/intent directories), and sessionID names the subdirectory (globally unique, so
// there are no clashes).
//
// noa is experimental: a failure to connect must not interrupt a real task. Errors are reported
// through onWarn and the built-in compaction is used.
// On success opts.Compaction is cleared, so agentcore does not warn about two context managers.
func enableNoa(opts *agentcore.Options, enabled func() bool, archiveRoot, sessionID string, onWarn func(string)) {
	if enabled == nil || !enabled() {
		return
	}
	if opts.OnWarn == nil {
		opts.OnWarn = onWarn
	}
	if err := noaadapter.Enable(opts, noaadapter.Options{
		ArchiveBaseDir: filepath.Join(archiveRoot, "noa"),
		SessionID:      sessionID,
		OnWarn:         onWarn,
	}); err != nil {
		if onWarn != nil {
			onWarn("could not enable noa compaction, falling back to the built-in one:" + err.Error())
		}
		return
	}
	// Compactor overrides Compaction, but agentcore warns every time both are set; clear it
	// explicitly.
	opts.Compaction = nil
}
