#!/bin/sh
# Echis supervisor script (Linux / macOS / Docker ENTRYPOINT)
#
# Usage:
#   ./start.sh                       run in the foreground (Ctrl-C to stop)
#   nohup ./start.sh >echis.log 2>&1 &   run in the background
#   ./start.sh -addr :9000           extra arguments go to echis unchanged
#
# It does one thing: run echis and, when the process exits, decide by the exit code whether to start it again.
#
#   0      stopped normally by the user   → leave the loop
#   75     the program asked to restart   → run again at once ("one-click update" or "roll back" on the page)
#   other  crash                          → run again after a backoff (1→2→4… up to 60 seconds)
#
# No download, SHA256 check or swap here on purpose: that logic would have to be written twice, for sh and
# bat, and it is exactly the part that must not go wrong. With a binary that cannot run, this script would
# faithfully start it over and over and the user would have to fix it by hand. So all of it stays in Go
# (the selfupdate package), done by echis itself on startup, and the script stays dumb.
set -u

cd "$(dirname "$0")" || exit 1

BIN=./echis
[ -x "$BIN" ] || { echo "[echis] executable $BIN not found" >&2; exit 1; }

RESTART_CODE=75
MAX_DELAY=60

child=0
stopping=0

# Forward the stop signal to echis.
#
# Docker needs this: docker stop only sends SIGTERM to PID 1 (this script) and not to its children.
# Without forwarding, echis never gets the signal, cannot shut down cleanly and is killed with SIGKILL
# 10 seconds later, cutting running tasks in the middle.
forward() {
	stopping=1
	if [ "$child" -ne 0 ]; then
		kill -TERM "$child" 2>/dev/null || true
	fi
}
trap forward INT TERM

delay=1
while :; do
	"$BIN" "$@" &
	child=$!

	# A signal interrupts wait, which then returns >128 while the child is still shutting down cleanly;
	# wait once more to get its real exit code.
	wait "$child"
	code=$?
	if [ "$code" -gt 128 ]; then
		wait "$child"
		code=$?
	fi
	child=0

	if [ "$stopping" -eq 1 ]; then
		echo "[echis] stopped"
		exit 0
	fi

	case "$code" in
		0)
			echo "[echis] exited normally"
			exit 0
			;;
		"$RESTART_CODE")
			# Update/rollback ready: echis does the swap on its next start (see selfupdate.Bootstrap).
			echo "[echis] restart requested (applying the new version)…"
			delay=1
			;;
		*)
			echo "[echis] exited with an error (code=$code), restarting in ${delay}s" >&2
			sleep "$delay"
			delay=$((delay * 2))
			[ "$delay" -gt "$MAX_DELAY" ] && delay=$MAX_DELAY
			;;
	esac
done
