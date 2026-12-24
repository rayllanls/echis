// Command echis runs the Echis backend: the dual SQLite graph stores,
// the event-driven exploration engine, and the JSON HTTP API consumed by the
// shadcn/ui frontend.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/config"
	"github.com/rayllanls/echis/sandbox"
	"github.com/rayllanls/echis/selfupdate"
	"github.com/rayllanls/echis/server"
)

// version is the build version, injected at release time via
// -ldflags "-X main.version=<tag>". Defaults to "dev" for local builds.
var version = "dev"

const banner = `
 _____ ____ _   _ ___ ____
| ____/ ___| | | |_ _/ ___|
|  _|| |   | |_| || |\___ \
| |__| |___|  _  || | ___) |
|_____\____|_| |_|___|____/
`

// printBanner writes the startup banner + version/runtime info to stdout.
func printBanner(addr string) {
	fmt.Print(banner)
	fmt.Println("  Autonomous AI penetration testing")
	fmt.Printf("  Version %s  ·  %s/%s  ·  %s  ·  listening on %s\n\n",
		version, runtime.GOOS, runtime.GOARCH, runtime.Version(), addr)
}

// main only maps run's result onto the process exit code. The exit code is part
// of the update protocol — the supervising start script reads it to decide
// whether to relaunch us (see selfupdate.ExitRestart) — so the body has to live
// in a function that can *return* rather than os.Exit past its own defers.
func main() {
	os.Exit(run())
}

func run() int {
	var (
		addr    = flag.String("addr", ":8787", "HTTP listen address")
		dataDir = flag.String("data", filepath.Join(config.BaseDir(), "data"), "data directory for SQLite stores (default: data/ next to the executable)")
		proxy   = flag.String("proxy", "127.0.0.1:8788", "traffic recording proxy address (empty to disable)")
	)
	flag.Parse()

	// From here on, the commands of the agents cannot find the credentials in the environment. It
	// comes first because it may start the process again, and Bootstrap counts every start.
	hideErr := config.HideSecrets()

	// hand the build version to the server package so GET /api/health can report it
	// to the frontend top bar.
	server.BuildVersion = version

	printBanner(*addr)

	// capture backend logs into the in-memory sink (still to stderr) so the /logs
	// page can show a live log stream. Do this first, to catch startup logs too.
	server.StartLogCapture()
	if hideErr != nil {
		log.Printf("[config] The credentials could not be fully hidden from the commands of the agents: %v", hideErr)
	}

	// Self-update bootstrap: swap in a staged binary, or count a post-swap boot
	// attempt and roll back if the new build keeps dying. Must run before we open
	// the stores or bind a port — this may end with "exit and let the start script
	// relaunch me", and there is no point paying for either first.
	action, upState := selfupdate.Bootstrap()
	server.SetBootUpdateState(upState)
	if action == selfupdate.Restart {
		return selfupdate.ExitRestart
	}

	// surface which config file the binary reads (absolute, so `go run`'s relative
	// "config.json" — resolved against the CWD — is unambiguous).
	cfgPath := config.Path()
	if abs, e := filepath.Abs(cfgPath); e == nil {
		cfgPath = abs
	}
	if _, e := os.Stat(cfgPath); e == nil {
		log.Printf("[config] Configuration file: %s", cfgPath)
	} else {
		log.Printf("[config] Configuration file: %s (not found; only the ECHIS_PG_DSN environment variable will be used)", cfgPath)
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, shutdown := shutdownContext(sigCtx)
	defer shutdown(agent.AbortShutdown)

	mgr, err := server.NewManager(*dataDir, *proxy)
	if err != nil {
		log.Fatalf("open stores: %v", err)
	}
	defer mgr.Close()

	// Surviving this long means a freshly swapped-in build actually works, so drop
	// the upgrade marker and stop counting attempts. Until it fires, every boot
	// increments the count and a build that keeps dying gets rolled back.
	settle := time.AfterFunc(selfupdate.SettleDelay, selfupdate.Settle)
	defer settle.Stop()

	skillDir := config.SkillDir()
	if abs, err := filepath.Abs(skillDir); err == nil {
		skillDir = abs
	}
	// The isolated area shows the real folder; a link to it would point nowhere there.
	if real, err := filepath.EvalSymlinks(skillDir); err == nil {
		skillDir = real
	}
	log.Printf("[config] Skill folder: %s", skillDir)
	// Before any agent runs; from here on the "bash" of this process is the isolated one.
	err = sandbox.Setup(sandbox.Options{Data: mgr.Dir(), App: config.BaseDir(), Skills: skillDir, CACert: mgr.RecordingCACert(),
		Wordlists: filepath.Join(mgr.Dir(), "wordlists")})
	switch {
	case err != nil:
		log.Printf("[sandbox] The commands of the agents will be REFUSED because they cannot be isolated: %v. See \"Command isolation\" in the README.", err)
	case sandbox.Enabled():
		log.Printf("[sandbox] The commands of the agents run isolated from this machine")
		limitNetwork(mgr, *addr)
	default:
		log.Printf("[sandbox] Command isolation is off: the commands of the agents can read what the server can, and the allowlist of a task is only checked in their text. Turn it on with ECHIS_SANDBOX=on; see \"Command isolation\" in the README.")
	}
	srv := server.New(ctx, mgr, skillDir, *dataDir, config.BaseDir())
	srv.LoadLanguage()
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Echis %s listening on %s (data=%s, workers=%d)", version, *addr, *dataDir, mgr.Workers())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve: %v", err)
		}
	}()

	// Two ways out: a signal (normal stop → exit 0, the start script stops looping)
	// or a staged update / rollback (→ exit 75, the script relaunches us and the
	// bootstrap above installs the new build).
	code := 0
	select {
	case <-ctx.Done():
	case <-server.RestartRequested():
		code = selfupdate.ExitRestart
		shutdown(agent.AbortShutdown)
	}

	log.Println("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	return code
}

// limitNetwork applies the allowlist of the tasks to the network of their commands. Only
// ECHIS_NETWORK_BLOCK=off leaves it out: when it cannot be applied, those commands are refused.
func limitNetwork(mgr *server.Manager, addr string) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ECHIS_NETWORK_BLOCK")), "off") {
		log.Printf("[sandbox] NETWORK BLOCKING IS OFF (ECHIS_NETWORK_BLOCK=off): the allowlist of a task is only checked in the text of the commands")
		return
	}
	if err := mgr.LimitNetwork(addr); err != nil {
		log.Fatalf("[sandbox] the network blocking could not start: %v", err)
	}
	if problem := sandbox.NetworkProblem(); problem != "" {
		log.Printf("[sandbox] Tasks with an allowlist will have their commands REFUSED because the network cannot be limited: %s. See \"Network blocking\" in the README.", problem)
	}
}

// shutdownContext deliberately does not derive from signalCtx. If it did, the
// parent's plain context.Canceled could win the race before AbortShutdown was
// attached to the child, losing the diagnostic cause in every running Agent.
func shutdownContext(signalCtx context.Context) (context.Context, context.CancelCauseFunc) {
	ctx, shutdown := context.WithCancelCause(context.Background())
	go func() {
		select {
		case <-signalCtx.Done():
			shutdown(agent.AbortShutdown)
		case <-ctx.Done():
		}
	}()
	return ctx, shutdown
}
