package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

// smokeEnv makes the child process started by the smoke test skip Bootstrap.
//
// Strictly speaking nothing would break without it: the child's os.Executable() is artex.new, so every
// derived path has the .new prefix and never touches the real update files. Relying on that
// coincidence is fragile, though; an explicit short circuit is obvious and saves a useless look at the
// disk.
const smokeEnv = "ARTEX_SELFUPDATE_SMOKE"

// Action is what Bootstrap tells main to do.
type Action int

const (
	// Continue: start the server as usual.
	Continue Action = iota
	// Restart: exit with ExitRestart at once and let the supervisor script start it again.
	Restart
)

// State describes the update state at this start, so /api/update/check can tell the frontend whether
// the last update worked or was rolled back.
type State struct {
	Pending     bool   // swapped but not confirmed stable yet
	RolledBack  bool   // this start has just rolled back automatically
	FailedStage bool   // the staged file failed validation/the smoke test and was discarded
	Detail      string // one sentence for the user
}

// Bootstrap runs at the very beginning of main, before listening on any port or opening the database.
//
// Three situations:
//
//  1. there is a staged artex.new → validate + smoke test; if it passes, swap and ask for a restart, otherwise discard it and keep the old version
//  2. only the marker file is there → the swap has just happened: count one attempt and roll back after enough failures in a row
//  3. nothing → normal start
func Bootstrap() (Action, State) {
	if os.Getenv(smokeEnv) != "" {
		return Continue, State{}
	}
	p, err := ResolvePaths()
	if err != nil {
		log.Printf("[update] bootstrap skipped: %v", err)
		return Continue, State{}
	}

	if _, err := os.Stat(p.New); err == nil {
		return applyStaged(p)
	}

	m, ok := readMarker(p.Marker)
	if !ok {
		return Continue, State{}
	}
	return confirmOrRollback(p, m)
}

// applyStaged handles a staged file: swap if it validates, discard otherwise.
//
// This is the only place in the update chain that replaces the executable, and the last gate: the
// smoke test stops corrupted downloads, wrong architectures and missing dynamic libraries. If a binary
// that cannot run got through, the supervisor script would start it over and over, and the Go code
// would never run, so there would be no automatic rollback.
func applyStaged(p Paths) (Action, State) {
	m, _ := readMarker(p.Marker)

	if err := verifyStaged(p); err != nil {
		log.Printf("[update] the downloaded version failed the check and was discarded; keeping the current one: %v", err)
		cleanStaged(p)
		_ = os.Remove(p.Marker)
		return Continue, State{FailedStage: true, Detail: "The new version failed the check and was discarded: " + err.Error()}
	}

	if err := swap(p); err != nil {
		log.Printf("[update] could not switch versions; keeping the current one: %v", err)
		cleanStaged(p)
		_ = os.Remove(p.Marker)
		return Continue, State{FailedStage: true, Detail: "Could not switch versions: " + err.Error()}
	}

	// Swapped. Keep the marker so the next start (the new version) confirms whether it is stable.
	m.Attempts = 0
	if m.StagedAt == 0 {
		m.StagedAt = time.Now().Unix()
	}
	if err := writeMarker(p.Marker, m); err != nil {
		log.Printf("[update] could not write the update marker (no automatic rollback): %v", err)
	}
	log.Printf("[update] switched to %s, exiting to restart (exit %d)", orUnknown(m.To), ExitRestart)
	return Restart, State{Pending: true}
}

// confirmOrRollback handles a start after the swap: count the attempts and bring the old version back
// above the limit.
//
// The count only increases once the Go code runs, so it covers "executes but crashes on startup"
// (incompatible config, port in use, failed DB migration); "cannot exec at all" is stopped by the
// smoke test before the swap. Both are needed.
func confirmOrRollback(p Paths, m marker) (Action, State) {
	m.Attempts++
	if m.Attempts > maxAttempts {
		if err := rollback(p); err != nil {
			// If even the rollback fails, do not restart again or it would loop forever. Clear the
			// marker and start with what there is: if that fails too, at least the log shows why.
			log.Printf("[update] the new version failed to start %d times in a row and the rollback failed: %v", maxAttempts, err)
			_ = os.Remove(p.Marker)
			return Continue, State{Detail: "The new version did not start and the rollback failed: " + err.Error()}
		}
		log.Printf("[update] the new version failed to start %d times in a row; went back to %s, exiting to restart (exit %d)",
			maxAttempts, orUnknown(m.From), ExitRestart)
		_ = os.Remove(p.Marker)
		return Restart, State{RolledBack: true, Detail: fmt.Sprintf("The new version did not start; went back to %s", orUnknown(m.From))}
	}
	if err := writeMarker(p.Marker, m); err != nil {
		log.Printf("[update] could not update the update marker: %v", err)
	}
	log.Printf("[update] starting the new version (attempt %d/%d); the update is confirmed once it runs stably",
		m.Attempts, maxAttempts)
	return Continue, State{Pending: true}
}

// Settle confirms the new version is stable and clears the update marker.
//
// main calls it with a delay after HTTP is listening: only surviving that time counts; otherwise the
// marker stays and the next start keeps counting until a rollback.
func Settle() {
	p, err := ResolvePaths()
	if err != nil {
		return
	}
	settle(p)
}

func settle(p Paths) {
	if _, ok := readMarker(p.Marker); !ok {
		return // not a start after an update, nothing to do
	}
	if err := os.Remove(p.Marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("[update] could not remove the update marker: %v", err)
		return
	}
	log.Printf("[update] the new version is stable, update finished (previous version kept as %s)", p.Old)
}

// SettleDelay is how long the new version must run to count as alive.
const SettleDelay = 30 * time.Second

// verifyStaged validates the staged file: compare the SHA256, then really run it once.
func verifyStaged(p Paths) error {
	want, err := os.ReadFile(p.Sum)
	if err != nil {
		return fmt.Errorf("read the checksum: %w", err)
	}
	got, err := fileSHA256(p.New)
	if err != nil {
		return fmt.Errorf("calculate the checksum: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(string(want)), got) {
		return errors.New("SHA256 does not match (damaged or modified download)")
	}
	return smokeTest(p.New)
}

// smokeTest starts the new binary with -h to confirm it really runs on this system.
// It stops a whole class of problems: truncated downloads, wrong architecture (exec format error),
// missing dependencies.
func smokeTest(bin string) error {
	if err := os.Chmod(bin, 0o755); err != nil {
		return fmt.Errorf("make it executable: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "-h")
	cmd.Env = append(os.Environ(), smokeEnv+"=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("the smoke test timed out (the new binary did not respond)")
	}
	if err != nil {
		snippet := strings.TrimSpace(string(out))
		if len(snippet) > 300 {
			snippet = snippet[:300] + "…"
		}
		return fmt.Errorf("the smoke test failed: %v: %s", err, snippet)
	}
	return nil
}

// swap replaces the current binary with the staged one.
//
// Both Unix and Windows allow renaming a running executable (Windows forbids deleting and overwriting,
// not renaming), so no platform split is needed and nothing has to be stopped first.
func swap(p Paths) error {
	// On Windows rename does not overwrite an existing target, so the .old of the last update must be
	// removed first.
	if err := os.Remove(p.Old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the old backup %s: %w", p.Old, err)
	}
	if err := os.Rename(p.Current, p.Old); err != nil {
		return fmt.Errorf("back up the current version: %w", err)
	}
	if err := os.Rename(p.New, p.Current); err != nil {
		// The swap failed after the current version was moved away: put it back, otherwise the next
		// start has no executable.
		if rerr := os.Rename(p.Old, p.Current); rerr != nil {
			return fmt.Errorf("could not install the new version (%v), and could not restore the current one: %w", err, rerr)
		}
		return fmt.Errorf("install the new version: %w", err)
	}
	_ = os.Remove(p.Sum)
	return nil
}

// rollback brings back the old version saved by swap.
func rollback(p Paths) error {
	if _, err := os.Stat(p.Old); err != nil {
		return fmt.Errorf("there is no backup %s to go back to: %w", p.Old, err)
	}
	// Move the new version that does not start to .failed for investigation instead of deleting it.
	failed := p.Current + ".failed"
	_ = os.Remove(failed)
	if err := os.Rename(p.Current, failed); err != nil {
		return fmt.Errorf("move the failed version away: %w", err)
	}
	if err := os.Rename(p.Old, p.Current); err != nil {
		return fmt.Errorf("restore the old version: %w", err)
	}
	return nil
}

// Rollback implements /api/update/rollback: go back to the previous version on request.
// It only swaps; the supervisor script restarts (the caller then exits with ExitRestart).
func Rollback() error {
	p, err := ResolvePaths()
	if err != nil {
		return err
	}
	if _, err := os.Stat(p.Old); err != nil {
		return errors.New("There is no previous version to go back to (" + p.Old + " does not exist)")
	}
	cleanStaged(p)
	if err := smokeTest(p.Old); err != nil {
		return fmt.Errorf("the previous version cannot run, rollback refused: %w", err)
	}
	// Swap the current one and the backup, so the rollback can be undone too.
	tmp := p.Current + ".swap"
	_ = os.Remove(tmp)
	if err := os.Rename(p.Current, tmp); err != nil {
		return fmt.Errorf("move the current version away: %w", err)
	}
	if err := os.Rename(p.Old, p.Current); err != nil {
		_ = os.Rename(tmp, p.Current)
		return fmt.Errorf("install the previous version: %w", err)
	}
	if err := os.Rename(tmp, p.Old); err != nil {
		log.Printf("[update] could not tidy the backup after the rollback (does not affect the server): %v", err)
	}
	_ = os.Remove(p.Marker)
	return nil
}

// HasBackup reports whether there is a previous version to go back to, for the frontend's rollback
// button.
func HasBackup() bool {
	p, err := ResolvePaths()
	if err != nil {
		return false
	}
	_, err = os.Stat(p.Old)
	return err == nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown version"
	}
	return s
}
