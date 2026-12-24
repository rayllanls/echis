//go:build unix

package sast

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The copy can belong to another user, as in Docker with data/ on a Windows disk.
func TestGitWithAnotherOwner(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	repo, bin, home := t.TempDir(), t.TempDir(), t.TempDir()
	if out, err := exec.Command(real, "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// Git's own test switch: treats every folder as belonging to someone else.
	script := "#!/bin/sh\nGIT_TEST_ASSUME_DIFFERENT_OWNER=1 exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := exec.Command("git", "-C", repo, "rev-parse", "--git-dir").Run(); err == nil {
		t.Skip("this git does not have the test switch")
	}
	if _, err := git(context.Background(), home, "-C", repo, "rev-parse", "--git-dir"); err != nil {
		t.Errorf("git: %v", err)
	}
	_, stderr, code, err := execute(context.Background(), Options{WorkDir: repo, CacheDir: home}, nil, "git", "rev-parse", "--git-dir")
	if err != nil || code != 0 {
		t.Errorf("git called by a scanner: %v, code %d: %s", err, code, stderr)
	}
}
