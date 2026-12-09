package postgres

import (
	"slices"
	"strings"
	"testing"

	"github.com/leonardovalde/dumpster/internal/engine"
)

func TestBuildDumpCommand(t *testing.T) {
	eng := New()
	cmd, err := eng.BuildDumpCommand(engine.DumpOptions{
		Conn: engine.ConnConfig{
			Host:     "localhost",
			Port:     5432,
			User:     "postgres",
			Password: "pg-secret",
		},
		Database: "app_prod",
		Tables: []engine.Table{
			{Schema: "public", Name: "users"},
			{Schema: "billing", Name: "invoices"},
		},
		Mode:         engine.DumpModeBoth,
		NoOwner:      true,
		NoPrivileges: true,
		Clean:        true,
		Format:       "custom",
	})
	if err != nil {
		t.Fatalf("BuildDumpCommand failed: %v", err)
	}

	wantArgs := []string{
		"pg_dump",
		"-h", "localhost",
		"-p", "5432",
		"-U", "postgres",
		"-F", "c",
		"--no-owner",
		"--no-privileges",
		"--clean",
		"-t", "public.users",
		"-t", "billing.invoices",
		"-d", "app_prod",
	}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Errorf("args mismatch:\n got: %v\nwant: %v", cmd.Args, wantArgs)
	}

	for _, a := range cmd.Args {
		if strings.Contains(a, "pg-secret") {
			t.Fatalf("password leaked into CLI args: %v", cmd.Args)
		}
	}
	if !slices.Contains(cmd.Env, "PGPASSWORD=pg-secret") {
		t.Errorf("expected PGPASSWORD in cmd.Env")
	}
}

func TestBuildDumpCommandModes(t *testing.T) {
	eng := New()

	schemaCmd, err := eng.BuildDumpCommand(engine.DumpOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 5432, User: "postgres"},
		Database: "sales",
		Mode:     engine.DumpModeSchemaOnly,
	})
	if err != nil {
		t.Fatalf("schema-only failed: %v", err)
	}
	if !slices.Contains(schemaCmd.Args, "--schema-only") {
		t.Errorf("expected --schema-only in %v", schemaCmd.Args)
	}

	dataCmd, err := eng.BuildDumpCommand(engine.DumpOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 5432, User: "postgres"},
		Database: "sales",
		Mode:     engine.DumpModeDataOnly,
	})
	if err != nil {
		t.Fatalf("data-only failed: %v", err)
	}
	if !slices.Contains(dataCmd.Args, "--data-only") {
		t.Errorf("expected --data-only in %v", dataCmd.Args)
	}
}

func TestBuildRestoreCommand(t *testing.T) {
	eng := New()

	plainCmd, err := eng.BuildRestoreCommand(engine.RestoreOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 5432, User: "postgres", Password: "pw"},
		Database: "sales",
		FilePath: "/tmp/sales.sql.gz",
	})
	if err != nil {
		t.Fatalf("plain restore failed: %v", err)
	}
	if plainCmd.Args[0] != "psql" {
		t.Errorf("expected psql, got %v", plainCmd.Args)
	}
	if !slices.Contains(plainCmd.Env, "PGPASSWORD=pw") {
		t.Errorf("expected PGPASSWORD in env")
	}

	customCmd, err := eng.BuildRestoreCommand(engine.RestoreOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 5432, User: "postgres"},
		Database: "sales",
		FilePath: "/tmp/sales.dump",
		Format:   "custom",
	})
	if err != nil {
		t.Fatalf("custom restore failed: %v", err)
	}
	if customCmd.Args[0] != "pg_restore" {
		t.Errorf("expected pg_restore, got %v", customCmd.Args)
	}
}

func TestFormatVersion(t *testing.T) {
	if got := formatVersion("16.4 (Debian 16.4-1.pgdg120+1)"); got != "postgres 16.4" {
		t.Errorf("got %q, want %q", got, "postgres 16.4")
	}
}
