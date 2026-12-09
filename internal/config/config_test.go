package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	sample := SampleConfig()
	if err := Save(path, sample); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if len(loaded.Contexts) != 2 {
		t.Fatalf("expected 2 contexts, got %d", len(loaded.Contexts))
	}
	if loaded.Contexts[0].Name != "prod-mysql" || loaded.Contexts[0].Port != 3306 {
		t.Errorf("unexpected first context: %+v", loaded.Contexts[0])
	}
	if loaded.Contexts[1].Name != "local-pg" || loaded.Contexts[1].Port != 5432 {
		t.Errorf("unexpected second context: %+v", loaded.Contexts[1])
	}
	if loaded.OutputDir != "~/dumps" {
		t.Errorf("expected output_dir ~/dumps, got %q", loaded.OutputDir)
	}
}

func TestDefaultsAndAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := `contexts:
  - name: maria
    engine: MariaDB
    user: root
  - name: pg
    engine: postgresql
    user: postgres
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if cfg.Contexts[0].Engine != "mysql" || cfg.Contexts[0].Port != 3306 || cfg.Contexts[0].Host != "localhost" {
		t.Errorf("unexpected mariadb normalization: %+v", cfg.Contexts[0])
	}
	if cfg.Contexts[1].Engine != "postgres" || cfg.Contexts[1].Port != 5432 {
		t.Errorf("unexpected postgres normalization: %+v", cfg.Contexts[1])
	}
	if cfg.OutputDir != "~/dumps" {
		t.Errorf("expected default output dir, got %q", cfg.OutputDir)
	}
}

func TestValidationErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")

	content := `contexts:
  - name: dup
    engine: mysql
    user: root
  - name: dup
    engine: postgres
    user: postgres
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected duplicate context error, got nil")
	}
}

func TestResolvePassword(t *testing.T) {
	const envKey = "DUMPSTER_TEST_SECRET_PASS"
	t.Setenv(envKey, "s3cr3t")

	ctx := ContextConfig{PasswordEnv: envKey}
	pass, ok := ctx.ResolvePassword()
	if !ok || pass != "s3cr3t" {
		t.Fatalf("expected (s3cr3t, true), got (%q, %v)", pass, ok)
	}

	empty := ContextConfig{}
	if _, ok := empty.ResolvePassword(); ok {
		t.Fatal("expected ok=false for empty PasswordEnv")
	}
}

func TestExpandPath(t *testing.T) {
	got := ExpandPath("~/dumps")
	if strings.HasPrefix(got, "~") {
		t.Errorf("expected ~ to be expanded, got %q", got)
	}
	if !strings.HasSuffix(got, filepath.Join("", "dumps")) {
		t.Errorf("expected path ending in dumps, got %q", got)
	}
}
