package config

import (
	"os"
	"testing"
)

func TestRenameOldVariables(t *testing.T) {
	t.Setenv("ARTEX_PG_DSN", "postgres://old/x")
	t.Setenv("ECHIS_PG_DSN", "")
	t.Setenv("ARTEX_LLM_MODEL", "old")
	t.Setenv("ECHIS_LLM_MODEL", "new")
	renameOldVariables()
	if got := os.Getenv("ECHIS_PG_DSN"); got != "postgres://old/x" {
		t.Errorf("ECHIS_PG_DSN = %q, want the value of the old name", got)
	}
	if got := os.Getenv("ECHIS_LLM_MODEL"); got != "new" {
		t.Errorf("ECHIS_LLM_MODEL = %q, the current name must win", got)
	}
	// The old one may carry the database password, which the commands must not see.
	if _, ok := os.LookupEnv("ARTEX_PG_DSN"); ok {
		t.Error("ARTEX_PG_DSN is still in the environment")
	}
}
