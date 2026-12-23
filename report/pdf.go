package report

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Autumn-27/artex/sast"
)

// ErrNoBrowser means this installation has no Chromium to print the PDF.
var ErrNoBrowser = errors.New("Chromium was not found; the PDF needs it")

// onePDF limits printing to one at a time: each browser uses hundreds of MB.
var onePDF = make(chan struct{}, 1)

// PDF prints a self-contained HTML page with the Chromium installed for the agents.
// The page quotes untrusted code: its policy (CSP) blocks scripts, and network is off.
func PDF(ctx context.Context, html []byte) ([]byte, error) {
	browser := findBrowser()
	if browser == "" {
		return nil, ErrNoBrowser
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	select {
	case onePDF <- struct{}{}:
		defer func() { <-onePDF }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "echis-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	page, out := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(page, html, 0o600); err != nil {
		return nil, err
	}
	args := []string{"--headless", "--disable-gpu", "--disable-dev-shm-usage", "--no-first-run",
		"--host-resolver-rules=MAP * ~NOTFOUND", "--user-data-dir=" + filepath.Join(dir, "profile"),
		"--no-pdf-header-footer", "--print-to-pdf=" + out}
	if os.Geteuid() == 0 {
		args = append(args, "--no-sandbox") // Chromium refuses its sandbox as root, as in the container.
	}
	cmd := exec.CommandContext(ctx, browser, append(args, "file://"+filepath.ToSlash(page))...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, sast.Env(dir), 5*time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("print PDF: %w", err)
	}
	return os.ReadFile(out)
}

func findBrowser() string {
	for _, name := range []string{"chrome-headless-shell", "chromium", "chromium-browser", "google-chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	root := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if root == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(cache, "ms-playwright")
	}
	for _, pattern := range []string{"chromium_headless_shell-*/*/chrome-headless-shell", "chromium-*/*/chrome"} {
		if found, _ := filepath.Glob(filepath.Join(root, pattern)); len(found) > 0 {
			return found[len(found)-1]
		}
	}
	return ""
}
