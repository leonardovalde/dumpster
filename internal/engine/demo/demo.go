package demo

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/leonardovalde/dumpster/internal/config"
	"github.com/leonardovalde/dumpster/internal/engine"
	"github.com/leonardovalde/dumpster/internal/engine/mysql"
	"github.com/leonardovalde/dumpster/internal/engine/postgres"
)

const (
	flavorMySQL    = "mysql"
	flavorPostgres = "postgres"

	chunksPerTable = 6
	chunkDelay     = 60 * time.Millisecond
)

var (
	_ engine.Engine          = (*Engine)(nil)
	_ engine.Versioner       = (*Engine)(nil)
	_ engine.Closer          = (*Engine)(nil)
	_ engine.StreamSimulator = (*Engine)(nil)
)

func init() {
	engine.Register("demo-mysql", func() engine.Engine {
		return NewMySQL()
	})
	engine.Register("demo-postgres", func() engine.Engine {
		return NewPostgres()
	})
}

// SampleConfig returns a ready-to-use demo configuration with MySQL and PostgreSQL contexts.
func SampleConfig() *config.Config {
	return &config.Config{
		Contexts: []config.ContextConfig{
			{
				Name:        "prod-mysql",
				Engine:      "demo-mysql",
				Host:        "db.example.internal",
				Port:        3306,
				User:        "backup",
				PasswordEnv: "PROD_MYSQL_PASS",
			},
			{
				Name:        "local-pg",
				Engine:      "demo-postgres",
				Host:        "localhost",
				Port:        5432,
				User:        "postgres",
				PasswordEnv: "PGPASSWORD",
			},
		},
		OutputDir: config.DefaultOutputDir(),
	}
}

type demoDatabase struct {
	name   string
	tables []engine.Table
}

// Engine is an in-memory simulated database engine for offline demos and testing.
type Engine struct {
	flavor    string
	version   string
	cfg       engine.ConnConfig
	connected bool
	databases []demoDatabase
}

// NewMySQL creates a simulated MySQL 8.0 engine.
func NewMySQL() *Engine {
	return &Engine{
		flavor:    flavorMySQL,
		version:   "mysql 8.0",
		databases: mysqlDemoDatabases(),
	}
}

// NewPostgres creates a simulated PostgreSQL 16.4 engine.
func NewPostgres() *Engine {
	return &Engine{
		flavor:    flavorPostgres,
		version:   "postgres 16.4",
		databases: postgresDemoDatabases(),
	}
}

// Name returns "mysql" or "postgres" so UI and command helpers apply engine-specific behavior.
func (e *Engine) Name() string {
	return e.flavor
}

// ServerVersion returns the simulated server version string.
func (e *Engine) ServerVersion() string {
	return e.version
}

// Connect stores the connection configuration without opening any network sockets.
func (e *Engine) Connect(ctx context.Context, cfg engine.ConnConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.cfg = cfg
	if e.cfg.Host == "" {
		if e.flavor == flavorPostgres {
			e.cfg.Host = "localhost"
		} else {
			e.cfg.Host = "db.example.internal"
		}
	}
	if e.cfg.Port == 0 {
		if e.flavor == flavorPostgres {
			e.cfg.Port = 5432
		} else {
			e.cfg.Port = 3306
		}
	}
	e.connected = true
	return nil
}

// Close marks the simulated connection closed.
func (e *Engine) Close() error {
	e.connected = false
	return nil
}

// ListDatabases returns the synthetic databases with aggregated table counts and sizes.
func (e *Engine) ListDatabases(ctx context.Context) ([]engine.Database, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dbs := make([]engine.Database, 0, len(e.databases))
	for _, d := range e.databases {
		var totalBytes int64
		for _, t := range d.tables {
			totalBytes += t.SizeBytes
		}
		dbs = append(dbs, engine.Database{
			Name:       d.name,
			SizeBytes:  totalBytes,
			TableCount: len(d.tables),
		})
	}
	return dbs, nil
}

// ListTables returns the synthetic tables for the requested database.
func (e *Engine) ListTables(ctx context.Context, db string) ([]engine.Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, d := range e.databases {
		if d.name == db {
			out := make([]engine.Table, len(d.tables))
			copy(out, d.tables)
			return out, nil
		}
	}
	return nil, fmt.Errorf("demo %s: database %q not found", e.flavor, db)
}

// BuildDumpCommand delegates to the real MySQL or PostgreSQL engine so the generated command is authentic.
func (e *Engine) BuildDumpCommand(opts engine.DumpOptions) (*exec.Cmd, error) {
	opts.Conn = e.mergeConn(opts.Conn)
	if e.flavor == flavorPostgres {
		return postgres.New().BuildDumpCommand(opts)
	}
	return mysql.New().BuildDumpCommand(opts)
}

// BuildRestoreCommand delegates to the real MySQL or PostgreSQL engine so the generated command is authentic.
func (e *Engine) BuildRestoreCommand(opts engine.RestoreOptions) (*exec.Cmd, error) {
	opts.Conn = e.mergeConn(opts.Conn)
	if e.flavor == flavorPostgres {
		return postgres.New().BuildRestoreCommand(opts)
	}
	return mysql.New().BuildRestoreCommand(opts)
}

// SimulateDump streams realistic synthetic SQL output for the selected tables without invoking CLI binaries.
func (e *Engine) SimulateDump(ctx context.Context, opts engine.DumpOptions, tables []engine.Table, w io.Writer, logFn func(string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	targetTables := tables
	if len(targetTables) == 0 {
		var err error
		targetTables, err = e.ListTables(ctx, opts.Database)
		if err != nil {
			return err
		}
	}

	conn := e.mergeConn(opts.Conn)
	if err := e.writeHeader(w, conn, opts); err != nil {
		return err
	}

	for _, tbl := range targetTables {
		if err := ctx.Err(); err != nil {
			return err
		}
		if logFn != nil {
			logFn(fmt.Sprintf("Dumping table %s (%d rows)...", tbl.DisplayName(), tbl.RowCount))
		}

		var err error
		if e.flavor == flavorPostgres {
			err = e.simulatePostgresTable(ctx, opts, tbl, w)
		} else {
			err = e.simulateMySQLTable(ctx, opts, tbl, w)
		}
		if err != nil {
			return err
		}

		if logFn != nil {
			logFn(fmt.Sprintf("Completed table %s", tbl.DisplayName()))
		}
	}

	if _, err := fmt.Fprintf(w, "\n-- Dump completed on %s\n", time.Now().UTC().Format("2006-01-02 15:04:05 UTC")); err != nil {
		return err
	}
	return nil
}

func (e *Engine) writeHeader(w io.Writer, conn engine.ConnConfig, opts engine.DumpOptions) error {
	if e.flavor == flavorPostgres {
		_, err := fmt.Fprintf(w,
			"--\n-- PostgreSQL database dump\n--\n\n"+
				"-- Dumped from database version 16.4\n"+
				"-- Dumped by dumpster demo mode (host=%s db=%s)\n\n"+
				"SET statement_timeout = 0;\n"+
				"SET lock_timeout = 0;\n"+
				"SET client_encoding = 'UTF8';\n"+
				"SET standard_conforming_strings = on;\n\n",
			conn.Host, opts.Database,
		)
		return err
	}

	_, err := fmt.Fprintf(w,
		"-- MySQL dump 10.13  Distrib 8.0.36, for dumpster demo\n"+
			"--\n-- Host: %s    Database: %s\n"+
			"-- ------------------------------------------------------\n"+
			"-- Server version\t8.0.36\n\n"+
			"/*!40101 SET NAMES utf8mb4 */;\n"+
			"/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;\n\n",
		conn.Host, opts.Database,
	)
	return err
}

func (e *Engine) simulateMySQLTable(ctx context.Context, opts engine.DumpOptions, tbl engine.Table, w io.Writer) error {
	if opts.Mode != engine.DumpModeDataOnly {
		ddl := fmt.Sprintf(
			"--\n-- Table structure for table `%s`\n--\n\n"+
				"DROP TABLE IF EXISTS `%s`;\n"+
				"CREATE TABLE `%s` (\n"+
				"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n"+
				"  `ref_key` varchar(64) NOT NULL,\n"+
				"  `payload` json DEFAULT NULL,\n"+
				"  `created_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,\n"+
				"  PRIMARY KEY (`id`),\n"+
				"  KEY `idx_%s_created_at` (`created_at`)\n"+
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;\n\n",
			tbl.Name, tbl.Name, tbl.Name, tbl.Name,
		)
		if _, err := io.WriteString(w, ddl); err != nil {
			return err
		}
	}

	if opts.Mode == engine.DumpModeSchemaOnly {
		return sleepWithContext(ctx, chunkDelay)
	}

	header := fmt.Sprintf(
		"--\n-- Dumping data for table `%s`\n--\n\n"+
			"LOCK TABLES `%s` WRITE;\n",
		tbl.Name, tbl.Name,
	)
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}

	nowStr := time.Now().UTC().Format("2006-01-02 15:04:05")
	for chunk := 0; chunk < chunksPerTable; chunk++ {
		if err := sleepWithContext(ctx, chunkDelay); err != nil {
			return err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "INSERT INTO `%s` (`id`, `ref_key`, `payload`, `created_at`) VALUES ", tbl.Name)
		for row := 0; row < 5; row++ {
			id := chunk*5 + row + 1
			if row > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "(%d,'%s-%06d','{\"source\":\"demo\",\"batch\":%d}','%s')", id, tbl.Name, id, chunk+1, nowStr)
		}
		b.WriteString(";\n")
		if _, err := io.WriteString(w, b.String()); err != nil {
			return err
		}
	}

	if _, err := io.WriteString(w, "UNLOCK TABLES;\n\n"); err != nil {
		return err
	}
	return nil
}

func (e *Engine) simulatePostgresTable(ctx context.Context, opts engine.DumpOptions, tbl engine.Table, w io.Writer) error {
	schema := tbl.Schema
	if schema == "" {
		schema = "public"
	}
	qualified := schema + "." + tbl.Name

	if opts.Mode != engine.DumpModeDataOnly {
		ddl := fmt.Sprintf(
			"--\n-- Name: %s; Type: TABLE; Schema: %s; Owner: -\n--\n\n"+
				"CREATE TABLE %s (\n"+
				"    id bigint NOT NULL,\n"+
				"    ref_key text NOT NULL,\n"+
				"    payload jsonb,\n"+
				"    created_at timestamp with time zone DEFAULT now() NOT NULL\n"+
				");\n\n",
			tbl.Name, schema, qualified,
		)
		if _, err := io.WriteString(w, ddl); err != nil {
			return err
		}
	}

	if opts.Mode == engine.DumpModeSchemaOnly {
		return sleepWithContext(ctx, chunkDelay)
	}

	header := fmt.Sprintf(
		"--\n-- Data for Name: %s; Type: TABLE DATA; Schema: %s; Owner: -\n--\n\n"+
			"COPY %s (id, ref_key, payload, created_at) FROM stdin;\n",
		tbl.Name, schema, qualified,
	)
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	for chunk := 0; chunk < chunksPerTable; chunk++ {
		if err := sleepWithContext(ctx, chunkDelay); err != nil {
			return err
		}
		var b strings.Builder
		for row := 0; row < 5; row++ {
			id := chunk*5 + row + 1
			fmt.Fprintf(&b, "%d\t%s-%06d\t{\"source\":\"demo\",\"batch\":%d}\t%s\n", id, tbl.Name, id, chunk+1, nowStr)
		}
		if _, err := io.WriteString(w, b.String()); err != nil {
			return err
		}
	}

	if _, err := io.WriteString(w, "\\.\n\n"); err != nil {
		return err
	}
	return nil
}

func (e *Engine) mergeConn(conn engine.ConnConfig) engine.ConnConfig {
	if conn.Host == "" {
		conn.Host = e.cfg.Host
	}
	if conn.Port == 0 {
		conn.Port = e.cfg.Port
	}
	if conn.User == "" {
		conn.User = e.cfg.User
	}
	if conn.Password == "" {
		conn.Password = e.cfg.Password
	}
	if conn.PasswordEnv == "" {
		conn.PasswordEnv = e.cfg.PasswordEnv
	}
	if conn.Database == "" {
		conn.Database = e.cfg.Database
	}
	if conn.SSLMode == "" {
		conn.SSLMode = e.cfg.SSLMode
	}

	if conn.Host == "" {
		if e.flavor == flavorPostgres {
			conn.Host = "localhost"
		} else {
			conn.Host = "db.example.internal"
		}
	}
	if conn.Port == 0 {
		if e.flavor == flavorPostgres {
			conn.Port = 5432
		} else {
			conn.Port = 3306
		}
	}
	if conn.User == "" {
		if e.flavor == flavorPostgres {
			conn.User = "postgres"
		} else {
			conn.User = "backup"
		}
	}
	return conn
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func mysqlDemoDatabases() []demoDatabase {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	return []demoDatabase{
		{
			name: "inventory",
			tables: []engine.Table{
				{Name: "warehouses", RowCount: 24, SizeBytes: 64 * kb},
				{Name: "stock_levels", RowCount: 412800, SizeBytes: 84 * mb},
				{Name: "shipments", RowCount: 95410, SizeBytes: 38 * mb},
				{Name: "suppliers", RowCount: 1180, SizeBytes: 512 * kb},
			},
		},
		{
			name: "sales",
			tables: []engine.Table{
				{Name: "customers", RowCount: 120430, SizeBytes: 48 * mb},
				{Name: "invoices", RowCount: 1204551, SizeBytes: 612 * mb},
				{Name: "audit_logs", RowCount: 18992004, SizeBytes: gbBytes(9.1)},
				{Name: "products", RowCount: 8211, SizeBytes: 2 * mb},
				{Name: "sessions", RowCount: 450002, SizeBytes: 97 * mb},
			},
		},
		{
			name: "users",
			tables: []engine.Table{
				{Name: "accounts", RowCount: 285900, SizeBytes: 118 * mb},
				{Name: "roles", RowCount: 18, SizeBytes: 32 * kb},
				{Name: "api_tokens", RowCount: 64210, SizeBytes: 19 * mb},
			},
		},
	}
}

func postgresDemoDatabases() []demoDatabase {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	return []demoDatabase{
		{
			name: "app_prod",
			tables: []engine.Table{
				{Schema: "public", Name: "organizations", RowCount: 14200, SizeBytes: 12 * mb},
				{Schema: "public", Name: "users", RowCount: 340120, SizeBytes: 145 * mb},
				{Schema: "public", Name: "projects", RowCount: 82450, SizeBytes: 64 * mb},
				{Schema: "public", Name: "deployments", RowCount: 1420900, SizeBytes: 520 * mb},
				{Schema: "billing", Name: "subscriptions", RowCount: 14190, SizeBytes: 9 * mb},
			},
		},
		{
			name: "analytics",
			tables: []engine.Table{
				{Schema: "analytics", Name: "page_views", RowCount: 24810500, SizeBytes: gbBytes(6.4)},
				{Schema: "analytics", Name: "events", RowCount: 12450000, SizeBytes: gbBytes(3.2)},
				{Schema: "analytics", Name: "funnels", RowCount: 1240, SizeBytes: 2 * mb},
				{Schema: "public", Name: "daily_rollups", RowCount: 184200, SizeBytes: 74 * mb},
			},
		},
		{
			name: "billing",
			tables: []engine.Table{
				{Schema: "billing", Name: "invoices", RowCount: 892410, SizeBytes: 410 * mb},
				{Schema: "billing", Name: "payments", RowCount: 904112, SizeBytes: 312 * mb},
				{Schema: "billing", Name: "ledger_entries", RowCount: 4215800, SizeBytes: gbBytes(1.4)},
				{Schema: "public", Name: "tax_rates", RowCount: 412, SizeBytes: 128 * kb},
			},
		},
	}
}

func gbBytes(n float64) int64 {
	return int64(n * 1024 * 1024 * 1024)
}
