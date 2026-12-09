package dump_test

import (
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leonardovalde/dumpster/internal/dump"
	"github.com/leonardovalde/dumpster/internal/engine"
	"github.com/leonardovalde/dumpster/internal/engine/demo"
	"github.com/leonardovalde/dumpster/internal/engine/mysql"
	"github.com/leonardovalde/dumpster/internal/engine/postgres"
)

func TestOutputFilename(t *testing.T) {
	now := time.Date(2026, 4, 15, 9, 7, 0, 0, time.UTC)

	tests := []struct {
		name string
		db   string
		opts engine.DumpOptions
		want string
	}{
		{
			name: "plain sql",
			db:   "sales",
			opts: engine.DumpOptions{Gzip: false, Format: "plain"},
			want: "sales_2026-04-15_0907.sql",
		},
		{
			name: "gzipped sql",
			db:   "sales",
			opts: engine.DumpOptions{Gzip: true, Format: "plain"},
			want: "sales_2026-04-15_0907.sql.gz",
		},
		{
			name: "custom format ignores gzip suffix",
			db:   "app_prod",
			opts: engine.DumpOptions{Gzip: true, Format: "custom"},
			want: "app_prod_2026-04-15_0907.dump",
		},
		{
			name: "sanitizes unsafe db name",
			db:   "../prod/sales db!",
			opts: engine.DumpOptions{Gzip: true},
			want: "prod_sales_db_2026-04-15_0907.sql.gz",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := dump.OutputFilename(tc.db, tc.opts, now)
			if got != tc.want {
				t.Fatalf("OutputFilename(%q) = %q, want %q", tc.db, got, tc.want)
			}
		})
	}
}

func TestFormatEquivalentCommand(t *testing.T) {
	const secret = "s3cr3t-raw-password!"

	t.Run("mysql with password env and gzip", func(t *testing.T) {
		eng := mysql.New()
		opts := engine.DefaultDumpOptions("mysql")
		opts.Database = "sales"
		opts.Tables = []engine.Table{{Name: "customers"}, {Name: "invoices"}}
		opts.Conn = engine.ConnConfig{
			Host:        "db.example.internal",
			Port:        3306,
			User:        "backup",
			Password:    secret,
			PasswordEnv: "PROD_MYSQL_PASS",
		}

		got, err := dump.FormatEquivalentCommand(eng, opts, "/tmp/sales.sql.gz")
		if err != nil {
			t.Fatalf("FormatEquivalentCommand error: %v", err)
		}
		if strings.Contains(got, secret) {
			t.Fatalf("command leaked raw password: %s", got)
		}
		if !strings.HasPrefix(got, "MYSQL_PWD=$PROD_MYSQL_PASS mysqldump ") {
			t.Fatalf("expected MYSQL_PWD=$PROD_MYSQL_PASS prefix, got: %s", got)
		}
		if !strings.HasSuffix(got, " | gzip > /tmp/sales.sql.gz") {
			t.Fatalf("expected gzip pipe redirect, got: %s", got)
		}
	})

	t.Run("mysql falls back to $MYSQL_PWD when PasswordEnv empty", func(t *testing.T) {
		eng := mysql.New()
		opts := engine.DefaultDumpOptions("mysql")
		opts.Database = "sales"
		opts.Gzip = false
		opts.Conn = engine.ConnConfig{
			Host:     "localhost",
			Port:     3306,
			User:     "root",
			Password: secret,
		}

		got, err := dump.FormatEquivalentCommand(eng, opts, "/tmp/sales.sql")
		if err != nil {
			t.Fatalf("FormatEquivalentCommand error: %v", err)
		}
		if strings.Contains(got, secret) {
			t.Fatalf("command leaked raw password: %s", got)
		}
		if !strings.HasPrefix(got, "MYSQL_PWD=$MYSQL_PWD mysqldump ") {
			t.Fatalf("expected MYSQL_PWD=$MYSQL_PWD prefix, got: %s", got)
		}
		if !strings.HasSuffix(got, " > /tmp/sales.sql") {
			t.Fatalf("expected plain redirect, got: %s", got)
		}
	})

	t.Run("postgres with password env and custom format", func(t *testing.T) {
		eng := postgres.New()
		opts := engine.DefaultDumpOptions("postgres")
		opts.Database = "app_prod"
		opts.Format = "custom"
		opts.Gzip = true
		opts.Tables = []engine.Table{{Schema: "billing", Name: "subscriptions"}}
		opts.Conn = engine.ConnConfig{
			Host:        "localhost",
			Port:        5432,
			User:        "postgres",
			Password:    secret,
			PasswordEnv: "PGPASSWORD",
		}

		got, err := dump.FormatEquivalentCommand(eng, opts, "/tmp/app_prod.dump")
		if err != nil {
			t.Fatalf("FormatEquivalentCommand error: %v", err)
		}
		if strings.Contains(got, secret) {
			t.Fatalf("command leaked raw password: %s", got)
		}
		if !strings.HasPrefix(got, "PGPASSWORD=$PGPASSWORD pg_dump ") {
			t.Fatalf("expected PGPASSWORD=$PGPASSWORD prefix, got: %s", got)
		}
		if !strings.Contains(got, "-F c") {
			t.Fatalf("expected custom format flag -F c, got: %s", got)
		}
		if strings.Contains(got, "| gzip") {
			t.Fatalf("custom format should not pipe through gzip: %s", got)
		}
		if !strings.HasSuffix(got, " > /tmp/app_prod.dump") {
			t.Fatalf("expected redirect to dump file, got: %s", got)
		}
	})

	t.Run("restore command formatting hides password", func(t *testing.T) {
		eng := mysql.New()
		got, err := dump.FormatRestoreCommand(eng, engine.RestoreOptions{
			Conn: engine.ConnConfig{
				Host:        "db.example.internal",
				Port:        3306,
				User:        "backup",
				Password:    secret,
				PasswordEnv: "PROD_MYSQL_PASS",
			},
			Database: "sales",
			FilePath: "/tmp/sales.sql.gz",
			Gzip:     true,
		})
		if err != nil {
			t.Fatalf("FormatRestoreCommand error: %v", err)
		}
		if strings.Contains(got, secret) {
			t.Fatalf("restore command leaked raw password: %s", got)
		}
		if !strings.HasPrefix(got, "gunzip -c /tmp/sales.sql.gz | MYSQL_PWD=$PROD_MYSQL_PASS mysql ") {
			t.Fatalf("unexpected restore command: %s", got)
		}
	})
}

func TestRunDemoMySQLGzip(t *testing.T) {
	eng, err := engine.New("demo-mysql")
	if err != nil {
		t.Fatalf("engine.New(demo-mysql) failed: %v", err)
	}
	defer engine.Close(eng)

	cfg := demo.SampleConfig()
	if len(cfg.Contexts) != 2 {
		t.Fatalf("expected 2 sample contexts, got %d", len(cfg.Contexts))
	}

	ctx := context.Background()
	if err := eng.Connect(ctx, engine.ConnConfig{
		Host:        cfg.Contexts[0].Host,
		Port:        cfg.Contexts[0].Port,
		User:        cfg.Contexts[0].User,
		PasswordEnv: cfg.Contexts[0].PasswordEnv,
	}); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	tables, err := eng.ListTables(ctx, "sales")
	if err != nil {
		t.Fatalf("ListTables(sales) failed: %v", err)
	}
	if len(tables) != 5 {
		t.Fatalf("expected 5 tables in sales, got %d", len(tables))
	}

	selected := []engine.Table{tables[0], tables[3]} // customers, products
	opts := engine.DefaultDumpOptions("mysql")
	opts.Database = "sales"
	opts.Tables = selected
	opts.Gzip = true
	opts.Conn = engine.ConnConfig{
		Host:        cfg.Contexts[0].Host,
		Port:        cfg.Contexts[0].Port,
		User:        cfg.Contexts[0].User,
		PasswordEnv: cfg.Contexts[0].PasswordEnv,
	}

	outPath := filepath.Join(t.TempDir(), "nested", "sales.sql.gz")

	var (
		seenTables = map[string]bool{}
		sawDone    bool
		finalProg  dump.Progress
	)

	err = dump.Run(ctx, eng, opts, selected, outPath, func(p dump.Progress) {
		if p.CurrentTable != "" {
			seenTables[p.CurrentTable] = true
		}
		if p.Done {
			sawDone = true
			finalProg = p
		}
	})
	if err != nil {
		t.Fatalf("dump.Run failed: %v", err)
	}

	if !sawDone {
		t.Fatal("expected final Done=true progress event")
	}
	if finalProg.Err != nil {
		t.Fatalf("expected nil final Err, got %v", finalProg.Err)
	}
	if finalProg.Percent != 1.0 {
		t.Fatalf("expected final Percent=1.0, got %v", finalProg.Percent)
	}
	if finalProg.BytesWritten <= 0 || finalProg.CompressedBytes <= 0 {
		t.Fatalf("expected positive byte counts, got written=%d compressed=%d", finalProg.BytesWritten, finalProg.CompressedBytes)
	}
	if finalProg.OutputPath != outPath {
		t.Fatalf("expected OutputPath=%q, got %q", outPath, finalProg.OutputPath)
	}
	for _, tbl := range selected {
		if !seenTables[tbl.Name] {
			t.Fatalf("expected progress callback to report table %q, saw %v", tbl.Name, seenTables)
		}
	}

	// Verify gzip file decompresses cleanly into valid SQL.
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open output file: %v", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gzr.Close()

	rawSQL, err := io.ReadAll(gzr)
	if err != nil {
		t.Fatalf("decompress output: %v", err)
	}
	sqlText := string(rawSQL)

	for _, needle := range []string{
		"-- Table structure for table `customers`",
		"CREATE TABLE `customers`",
		"INSERT INTO `customers`",
		"-- Table structure for table `products`",
		"CREATE TABLE `products`",
		"INSERT INTO `products`",
	} {
		if !strings.Contains(sqlText, needle) {
			t.Errorf("expected decompressed SQL to contain %q", needle)
		}
	}
}

func TestRunDemoPostgresAndCancellation(t *testing.T) {
	eng, err := engine.New("demo-postgres")
	if err != nil {
		t.Fatalf("engine.New(demo-postgres) failed: %v", err)
	}
	defer engine.Close(eng)

	ctx := context.Background()
	if err := eng.Connect(ctx, engine.ConnConfig{Host: "localhost", Port: 5432, User: "postgres"}); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	tables, err := eng.ListTables(ctx, "app_prod")
	if err != nil {
		t.Fatalf("ListTables(app_prod) failed: %v", err)
	}
	// Pick billing.subscriptions to verify non-public schema tracking.
	var billingTbl engine.Table
	for _, tbl := range tables {
		if tbl.Schema == "billing" {
			billingTbl = tbl
			break
		}
	}
	if billingTbl.Name == "" {
		t.Fatal("expected a billing schema table in demo-postgres app_prod")
	}

	outPath := filepath.Join(t.TempDir(), "app_prod.sql")
	opts := engine.DefaultDumpOptions("postgres")
	opts.Database = "app_prod"
	opts.Gzip = false

	var seenDisplayName bool
	if err := dump.Run(ctx, eng, opts, []engine.Table{billingTbl}, outPath, func(p dump.Progress) {
		if p.CurrentTable == billingTbl.DisplayName() {
			seenDisplayName = true
		}
	}); err != nil {
		t.Fatalf("dump.Run failed: %v", err)
	}
	if !seenDisplayName {
		t.Fatalf("expected progress to track %q", billingTbl.DisplayName())
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if !strings.Contains(string(data), "COPY "+billingTbl.QualifiedName()) {
		t.Fatalf("expected COPY statement for %s", billingTbl.QualifiedName())
	}

	// Verify canceled dump removes partial output file.
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancelPath := filepath.Join(t.TempDir(), "canceled.sql.gz")
	cancelOpts := engine.DefaultDumpOptions("postgres")
	cancelOpts.Database = "app_prod"
	cancelOpts.Gzip = true

	err = dump.Run(cancelCtx, eng, cancelOpts, tables, cancelPath, func(p dump.Progress) {
		if p.BytesWritten > 0 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("expected error when context is canceled")
	}
	if _, statErr := os.Stat(cancelPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected partial file to be removed on cancellation, stat err: %v", statErr)
	}
}
