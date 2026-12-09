package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/leonardovalde/dumpster/internal/engine"
)

func init() {
	engine.Register("postgres", func() engine.Engine {
		return New()
	})
}

// Engine implements engine.Engine for PostgreSQL.
type Engine struct {
	conn        *pgx.Conn
	cfg         engine.ConnConfig
	connectedDB string
	version     string
}

// New creates a new PostgreSQL engine instance.
func New() *Engine {
	return &Engine{}
}

// Name returns the engine identifier.
func (e *Engine) Name() string {
	return "postgres"
}

// ServerVersion returns a concise server version string like "postgres 16.4".
func (e *Engine) ServerVersion() string {
	if e.version != "" {
		return e.version
	}
	return "postgres"
}

// Connect establishes a connection to PostgreSQL using pgx.
func (e *Engine) Connect(ctx context.Context, cfg engine.ConnConfig) error {
	if e.conn != nil {
		_ = e.conn.Close(ctx)
		e.conn = nil
	}

	if cfg.Host == "" {
		cfg.Host = "localhost"
	}
	if cfg.Port == 0 {
		cfg.Port = 5432
	}
	dbName := cfg.Database
	if dbName == "" {
		dbName = "postgres"
	}

	conn, err := pgx.Connect(ctx, buildConnURL(cfg, dbName))
	if err != nil {
		return fmt.Errorf("postgres connect (%s:%d/%s): %w", cfg.Host, cfg.Port, dbName, err)
	}

	if err := conn.Ping(ctx); err != nil {
		_ = conn.Close(ctx)
		return fmt.Errorf("postgres ping: %w", err)
	}

	e.conn = conn
	e.cfg = cfg
	e.connectedDB = dbName

	var rawVersion string
	if err := conn.QueryRow(ctx, "SHOW server_version").Scan(&rawVersion); err == nil {
		e.version = formatVersion(rawVersion)
	}
	return nil
}

// Close terminates the active PostgreSQL connection.
func (e *Engine) Close() error {
	if e.conn != nil {
		err := e.conn.Close(context.Background())
		e.conn = nil
		return err
	}
	return nil
}

// ListDatabases lists non-template databases on the PostgreSQL server.
func (e *Engine) ListDatabases(ctx context.Context) ([]engine.Database, error) {
	if e.conn == nil {
		return nil, errors.New("postgres: not connected")
	}

	const query = `
		SELECT
			datname,
			pg_database_size(datname) AS size_bytes
		FROM pg_database
		WHERE datistemplate = false AND datallowconn = true
		ORDER BY datname ASC
	`

	rows, err := e.conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("postgres list databases: %w", err)
	}
	defer rows.Close()

	var dbs []engine.Database
	for rows.Next() {
		var db engine.Database
		if err := rows.Scan(&db.Name, &db.SizeBytes); err != nil {
			return nil, fmt.Errorf("postgres scan database: %w", err)
		}
		dbs = append(dbs, db)
	}
	return dbs, rows.Err()
}

// ListTables lists user tables in the specified database. Because PostgreSQL catalogs
// are per-database, this opens a short-lived connection when dbName differs from the initial DB.
func (e *Engine) ListTables(ctx context.Context, dbName string) ([]engine.Table, error) {
	if e.conn == nil {
		return nil, errors.New("postgres: not connected")
	}
	if strings.TrimSpace(dbName) == "" {
		return nil, errors.New("postgres: database name is required")
	}

	targetConn := e.conn
	if dbName != e.connectedDB {
		var err error
		targetConn, err = pgx.Connect(ctx, buildConnURL(e.cfg, dbName))
		if err != nil {
			return nil, fmt.Errorf("postgres connect db %q: %w", dbName, err)
		}
		defer targetConn.Close(ctx)
	}

	const query = `
		SELECT
			n.nspname AS schema_name,
			c.relname AS table_name,
			GREATEST(COALESCE(s.n_live_tup, 0), GREATEST(c.reltuples::bigint, 0)) AS row_count,
			pg_total_relation_size(c.oid) AS size_bytes
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_stat_user_tables s ON s.relid = c.oid
		WHERE c.relkind IN ('r', 'p')
			AND n.nspname NOT IN ('pg_catalog', 'information_schema')
			AND n.nspname NOT LIKE 'pg_toast%'
		ORDER BY n.nspname ASC, c.relname ASC
	`

	rows, err := targetConn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("postgres list tables (%s): %w", dbName, err)
	}
	defer rows.Close()

	var tables []engine.Table
	for rows.Next() {
		var t engine.Table
		if err := rows.Scan(&t.Schema, &t.Name, &t.RowCount, &t.SizeBytes); err != nil {
			return nil, fmt.Errorf("postgres scan table: %w", err)
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}

// BuildDumpCommand constructs a pg_dump command for the given options.
// Password is passed via PGPASSWORD in cmd.Env so it never appears in CLI args.
func (e *Engine) BuildDumpCommand(opts engine.DumpOptions) (*exec.Cmd, error) {
	if strings.TrimSpace(opts.Database) == "" {
		return nil, errors.New("postgres: database is required for dump")
	}

	conn := e.mergeConn(opts.Conn)

	args := []string{
		"-h", conn.Host,
		"-p", strconv.Itoa(conn.Port),
		"-U", conn.User,
	}

	if opts.Format == "custom" {
		args = append(args, "-F", "c")
	}

	switch opts.Mode {
	case engine.DumpModeSchemaOnly:
		args = append(args, "--schema-only")
	case engine.DumpModeDataOnly:
		args = append(args, "--data-only")
	}

	if opts.NoOwner {
		args = append(args, "--no-owner")
	}
	if opts.NoPrivileges {
		args = append(args, "--no-privileges")
	}
	if opts.Clean {
		args = append(args, "--clean")
	}

	for _, t := range opts.Tables {
		args = append(args, "-t", t.QualifiedName())
	}

	args = append(args, "-d", opts.Database)

	cmd := exec.Command("pg_dump", args...)
	cmd.Env = append(os.Environ(), buildEnv(conn)...)
	return cmd, nil
}

// BuildRestoreCommand constructs a psql (plain SQL) or pg_restore (custom format) command.
func (e *Engine) BuildRestoreCommand(opts engine.RestoreOptions) (*exec.Cmd, error) {
	if strings.TrimSpace(opts.Database) == "" {
		return nil, errors.New("postgres: database is required for restore")
	}

	conn := e.mergeConn(opts.Conn)

	if opts.Format == "custom" || strings.HasSuffix(strings.ToLower(opts.FilePath), ".dump") {
		args := []string{
			"-h", conn.Host,
			"-p", strconv.Itoa(conn.Port),
			"-U", conn.User,
			"-d", opts.Database,
			"--no-owner",
		}
		if opts.FilePath != "" {
			args = append(args, opts.FilePath)
		}
		cmd := exec.Command("pg_restore", args...)
		cmd.Env = append(os.Environ(), buildEnv(conn)...)
		return cmd, nil
	}

	args := []string{
		"-h", conn.Host,
		"-p", strconv.Itoa(conn.Port),
		"-U", conn.User,
		"-d", opts.Database,
		"-v", "ON_ERROR_STOP=1",
	}
	cmd := exec.Command("psql", args...)
	cmd.Env = append(os.Environ(), buildEnv(conn)...)
	return cmd, nil
}

func (e *Engine) mergeConn(conn engine.ConnConfig) engine.ConnConfig {
	if conn.Host == "" {
		conn.Host = e.cfg.Host
	}
	if conn.Host == "" {
		conn.Host = "localhost"
	}
	if conn.Port == 0 {
		conn.Port = e.cfg.Port
		if conn.Port == 0 {
			conn.Port = 5432
		}
	}
	if conn.User == "" {
		conn.User = e.cfg.User
	}
	if conn.Password == "" {
		conn.Password = e.cfg.Password
	}
	if conn.SSLMode == "" {
		conn.SSLMode = e.cfg.SSLMode
	}
	return conn
}

func buildEnv(conn engine.ConnConfig) []string {
	var env []string
	if conn.Password != "" {
		env = append(env, "PGPASSWORD="+conn.Password)
	}
	if conn.SSLMode != "" {
		env = append(env, "PGSSLMODE="+conn.SSLMode)
	}
	return env
}

func buildConnURL(cfg engine.ConnConfig, dbName string) string {
	u := &url.URL{
		Scheme: "postgres",
		Host:   fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Path:   "/" + dbName,
	}
	if cfg.Password != "" {
		u.User = url.UserPassword(cfg.User, cfg.Password)
	} else if cfg.User != "" {
		u.User = url.User(cfg.User)
	}
	if cfg.SSLMode != "" {
		q := u.Query()
		q.Set("sslmode", cfg.SSLMode)
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// formatVersion normalizes e.g. "16.4 (Debian 16.4-1.pgdg120+1)" -> "postgres 16.4".
func formatVersion(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "postgres"
	}
	ver := strings.Fields(raw)[0]
	return "postgres " + ver
}
