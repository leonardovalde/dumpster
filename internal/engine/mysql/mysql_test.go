package mysql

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
			Host:     "db.internal",
			Port:     3306,
			User:     "backup",
			Password: "secret-password",
		},
		Database: "sales",
		Tables: []engine.Table{
			{Name: "customers"},
			{Name: "invoices"},
		},
		Mode:              engine.DumpModeBoth,
		SingleTransaction: true,
		Routines:          true,
		Triggers:          true,
	})
	if err != nil {
		t.Fatalf("BuildDumpCommand failed: %v", err)
	}

	if !strings.HasSuffix(cmd.Path, "mysqldump") && cmd.Args[0] != "mysqldump" {
		t.Errorf("expected mysqldump command, got %q", cmd.Args[0])
	}

	wantArgs := []string{
		"mysqldump",
		"-h", "db.internal",
		"-P", "3306",
		"-u", "backup",
		"--single-transaction",
		"--routines",
		"--triggers",
		"sales",
		"customers",
		"invoices",
	}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Errorf("args mismatch:\n got: %v\nwant: %v", cmd.Args, wantArgs)
	}

	// Ensure password is in Env and never in CLI args.
	for _, a := range cmd.Args {
		if strings.Contains(a, "secret-password") {
			t.Fatalf("password leaked into CLI args: %v", cmd.Args)
		}
	}
	if !slices.Contains(cmd.Env, "MYSQL_PWD=secret-password") {
		t.Errorf("expected MYSQL_PWD in cmd.Env")
	}
}

func TestBuildDumpCommandModes(t *testing.T) {
	eng := New()

	schemaCmd, err := eng.BuildDumpCommand(engine.DumpOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 3306, User: "root"},
		Database: "sales",
		Mode:     engine.DumpModeSchemaOnly,
	})
	if err != nil {
		t.Fatalf("schema-only failed: %v", err)
	}
	if !slices.Contains(schemaCmd.Args, "--no-data") {
		t.Errorf("expected --no-data in args: %v", schemaCmd.Args)
	}

	dataCmd, err := eng.BuildDumpCommand(engine.DumpOptions{
		Conn:     engine.ConnConfig{Host: "localhost", Port: 3306, User: "root"},
		Database: "sales",
		Mode:     engine.DumpModeDataOnly,
	})
	if err != nil {
		t.Fatalf("data-only failed: %v", err)
	}
	if !slices.Contains(dataCmd.Args, "--no-create-info") {
		t.Errorf("expected --no-create-info in args: %v", dataCmd.Args)
	}
}

func TestBuildDumpCommandRequiresDatabase(t *testing.T) {
	eng := New()
	if _, err := eng.BuildDumpCommand(engine.DumpOptions{}); err == nil {
		t.Fatal("expected error when database is empty")
	}
}

func TestBuildRestoreCommand(t *testing.T) {
	eng := New()
	cmd, err := eng.BuildRestoreCommand(engine.RestoreOptions{
		Conn: engine.ConnConfig{
			Host:     "localhost",
			Port:     3307,
			User:     "admin",
			Password: "pw",
		},
		Database: "sales",
	})
	if err != nil {
		t.Fatalf("BuildRestoreCommand failed: %v", err)
	}
	want := []string{"mysql", "-h", "localhost", "-P", "3307", "-u", "admin", "sales"}
	if !slices.Equal(cmd.Args, want) {
		t.Errorf("got %v, want %v", cmd.Args, want)
	}
	if !slices.Contains(cmd.Env, "MYSQL_PWD=pw") {
		t.Errorf("expected MYSQL_PWD in env")
	}
}

func TestFormatVersion(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"8.0.36-0ubuntu0.22.04.1", "mysql 8.0"},
		{"11.4.2-MariaDB-ubu2404", "mariadb 11.4"},
		{"", "mysql"},
	}
	for _, tc := range tests {
		if got := formatVersion(tc.raw); got != tc.want {
			t.Errorf("formatVersion(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
