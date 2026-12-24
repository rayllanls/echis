package server

import (
	"context"
	"database/sql"
	"maps"
	"os"
	"slices"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/rayllanls/echis/db"
)

// TestMain acquires a PostgreSQL advisory lock (7337741002) for the entire
// server test suite so cross-package DELETE cleanup races with db/agent
// packages are avoided when running `go test ./...`.
func TestMain(m *testing.M) {
	dsn, _, err := db.DSN()
	if err != nil || os.Getenv(networkTestEnv) != "" { // a child of a test that already has the lock
		os.Exit(m.Run())
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil || conn.Ping() != nil {
		os.Exit(m.Run())
	}
	defer conn.Close()
	if _, err := conn.Exec(`SELECT pg_advisory_lock(7337741002)`); err != nil {
		os.Exit(m.Run())
	}
	defer conn.Exec(`SELECT pg_advisory_unlock(7337741002)`) //nolint:errcheck
	os.Exit(m.Run())
}

// newTestServer is New for tests: when the test ends it stops the agents of the restored and created
// tasks and waits for them, so that they do not run into the server of the next test.
func newTestServer(t *testing.T, m *Manager, skillDir, dataDir, keyDir string) *Server {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	s := New(ctx, m, skillDir, dataDir, keyDir)
	t.Cleanup(func() {
		stop()
		stopTasks(s)
	})
	return s
}

func stopTasks(s *Server) {
	s.engine.runtimeMu.Lock()
	ids := slices.Collect(maps.Keys(s.engine.runtimes))
	s.engine.runtimeMu.Unlock()
	for _, id := range ids {
		s.engine.StopTask(id)
	}
}
