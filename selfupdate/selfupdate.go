// Package selfupdate implements the one-click update from the page: get the new binary from the GitHub
// Release, verify it, stage it and swap it atomically at the next start.
//
// Division of work (see start.sh / start.bat):
//
//	startup script = a dumb supervisor loop that only decides by the exit code whether to start again
//	this package   = all the error-prone logic (download / SHA256 / smoke test / swap / rollback on failure)
//
// The swap is in Go and not in the scripts because the sha256 check and the smoke test would have to
// be written twice, for sh and bat (sha256sum / shasum / certutil), and this is exactly the step that
// must not go wrong: with a binary that cannot run, the supervisor would faithfully start it over and
// over and the user would have to fix it by hand on the machine.
//
// A full update takes three process starts:
//
//  1. the old server gets /api/update/apply → download and verify → stage artex.new → exit 75
//  2. the script starts the old version again → Bootstrap finds artex.new → verify + smoke test → swap → exit 75
//  3. the script starts it again, now the new version → Bootstrap counts one attempt → the marker is cleared after a successful start
//
// Any failure goes back to the old version: in step 2, if verification fails the staged file is
// deleted and the old version keeps running; in step 3, if 3 starts in a row do not live long enough
// to clear the marker, artex.old is swapped back automatically.
package selfupdate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ExitRestart is the exit code that asks the supervisor to start us again (EX_TEMPFAIL). The startup
// script runs again at once without counting it as a crash. 0 = stopped normally by the user (the
// script leaves the loop); anything else is a crash.
const ExitRestart = 75

// maxAttempts is how many starts are allowed after the swap. Every start of the new version adds 1 and
// surviving settleDelay clears the marker; after maxAttempts crashes in a row the new version cannot
// start at all and is rolled back.
const maxAttempts = 3

// Paths are all the files of an update, kept in the **directory of the executable**.
// The CWD is not used on purpose: as a service it may be / or anything else, the staged file would
// land elsewhere and the swap would not work.
type Paths struct {
	Dir     string // directory of the executable
	Current string // binary running now          artex      / artex.exe
	New     string // staged new version          artex.new  / artex.new.exe
	Sum     string // sha256 of the new one (hex) artex.new.sha256 / artex.new.exe.sha256
	Old     string // old version saved on swap   artex.old  / artex.old.exe
	Marker  string // update state marker         artex.upgrade.json
}

// ResolvePaths derives every update path from the current executable.
//
// On Windows .new/.old must keep the .exe suffix too, otherwise the smoke test and the run after the
// swap fail, so the suffix is removed first and added back to keep the names symmetric.
func ResolvePaths() (Paths, error) {
	exe, err := os.Executable()
	if err != nil {
		return Paths{}, fmt.Errorf("find the executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	name := filepath.Base(exe)
	ext := filepath.Ext(name) // ".exe" on Windows, usually empty on Unix
	stem := strings.TrimSuffix(name, ext)

	join := func(suffix string) string { return filepath.Join(dir, stem+suffix+ext) }
	return Paths{
		Dir:     dir,
		Current: exe,
		New:     join(".new"),
		Sum:     join(".new") + ".sha256",
		Old:     join(".old"),
		Marker:  filepath.Join(dir, stem+".upgrade.json"),
	}, nil
}

// marker records the progress of a swap, to roll back automatically when the new version does not
// start.
type marker struct {
	From     string `json:"from"`     // version before the update
	To       string `json:"to"`       // target version
	Attempts int    `json:"attempts"` // starts attempted after the swap
	StagedAt int64  `json:"staged_at"`
}

func readMarker(path string) (marker, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return marker{}, false
	}
	var m marker
	if json.Unmarshal(b, &m) != nil {
		return marker{}, false
	}
	return m, true
}

func writeMarker(path string, m marker) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// cleanStaged removes the staged file. Used after a successful swap, a failed verification or a
// cancellation, so a leftover artex.new is not tried again at the next start.
func cleanStaged(p Paths) {
	_ = os.Remove(p.New)
	_ = os.Remove(p.Sum)
}

// CompareVersions compares two versions and returns -1/0/1 (a<b / a==b / a>b).
// ok=false means at least one is not comparable (such as "dev" of a local build or
// "0.3.7-2-gabc1234-dirty" from git describe). The caller must then disable the one-click update,
// otherwise a development build would be "upgraded" to the official version, overwriting uncommitted
// changes.
func CompareVersions(a, b string) (int, bool) {
	av, aok := parseVersion(a)
	bv, bok := parseVersion(b)
	if !aok || !bok {
		return 0, false
	}
	for i := range 3 {
		if av[i] != bv[i] {
			if av[i] < bv[i] {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

// parseVersion parses "v0.3.7" / "0.3.7" into [3]int.
//
// It only accepts the clean three-part form: outside a tag build.sh uses git describe and produces
// versions with a suffix such as "0.3.7-2-gabc1234", which must be judged not comparable instead of
// being taken for 0.3.7. Otherwise a development build would look up to date or be overwritten by the
// official version.
func parseVersion(s string) ([3]int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return [3]int{}, false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// InDocker reports whether the process runs in a container. Under Docker the swap writes to the
// container's writable layer, and `docker compose up -d` goes back to the version in the image. That
// is expected (the user is pulling a new image then), but the frontend must be able to say so.
func InDocker() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	b, err := os.ReadFile("/proc/1/cgroup")
	if err != nil {
		return false
	}
	s := string(b)
	return strings.Contains(s, "docker") || strings.Contains(s, "containerd")
}
