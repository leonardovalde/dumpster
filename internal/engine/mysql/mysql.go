package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/leonardovalde/dumpster/internal/engine"
)

func init() {
	engine.Register("mysql", func() engine.Engine {
		return New()
	})
}

// Engine implements engine.Engine for MySQL and MariaDB.
type Engine struct {
	db      *sql.DB
	cfg     engine.ConnConfig
	version string
}

// New creates a new MySQL/MariaDB engine instance.
func New() *Engine {
	return &Engine{}
}

// Name returns the engine identifier.
func (e *Engine) Name() string {
	return "mysql"
}

// ServerVersion returns a concise version string such as "mysql 8.0" or "mariadb 11.4".
func (e *Engine) ServerVersion() string {
	if e.version != "" {
		return e.version
	}
	return "mysql"
}

// Connect establishes a connection to MySQL/MariaDB and verifies reachability.
func (e *Engine) Connect(ctx context.Context, cfg engine.ConnConfig) error {
	if e.db != nil {
		_ = e.db.Close()
		e.db = nil
	}

	port := cfg.Port
	if port == 0 {
		port = 3306
	}
	host := cfg.Host
	if host == "" {
		host = "localhost"
	}

	dsnCfg := mysqldriver.NewConfig()
	dsnCfg.User = cfg.User
	dsnCfg.Passwd = cfg.Password
	dsnCfg.Net = "tcp"
	dsnCfg.Addr = fmt.Sprintf("%s:%d", host, port)
	dsnCfg.DBName = cfg.Database
	dsnCfg.Timeout = 10 * time.Second
	dsnCfg.ReadTimeout = 30 * time.Second
	dsnCfg.ParseTime = true
	if cfg.SSLMode != "" && cfg.SSLMode != "disable" {
		dsnCfg.TLSConfig = cfg.SSLMode
	}

	db, err := sql.Open("mysql", dsnCfg.FormatDSN())
	if err != nil {
		return fmt.Errorf("mysql open: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("mysql connect (%s:%d): %w", host, port, err)
	}

	e.db = db
	e.cfg = cfg
	e.cfg.Host = host
	e.cfg.Port = port

	var rawVersion string
	if err := db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&rawVersion); err == nil {
		e.version = formatVersion(rawVersion)
	}
	return nil
}

// Close closes the underlying connection pool.
func (e *Engine) Close() error {
	if e.db != nil {
		err := e.db.Close()
		e.db = nil
		return err
	}
	return nil
}

// ListDatabases lists non-system schemas along with aggregate table counts and sizes.
func (e *Engine) ListDatabases(ctx context.Context) ([]engine.Database, error) {
	if e.db == nil {
		return nil, errors.New("mysql: not connected")
	}

	const query = `
		SELECT
			s.SCHEMA_NAME,
			COALESCE(COUNT(t.TABLE_NAME), 0) AS table_count,
			COALESCE(SUM(COALESCE(t.DATA_LENGTH, 0) + COALESCE(t.INDEX_LENGTH, 0)), 0) AS size_bytes
		FROM information_schema.SCHEMATA s
		LEFT JOIN information_schema.TABLES t
			ON s.SCHEMA_NAME = t.TABLE_SCHEMA AND t.TABLE_TYPE = 'BASE TABLE'
		WHERE s.SCHEMA_NAME NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
		GROUP BY s.SCHEMA_NAME
		ORDER BY s.SCHEMA_NAME ASC
	`

	rows, err := e.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("mysql list databases: %w", err)
	}
	defer rows.Close()

	var dbs []engine.Database
	for rows.Next() {
		var db engine.Database
		if err := rows.Scan(&db.Name, &db.TableCount, &db.SizeBytes); err != nil {
			return nil, fmt.Errorf("mysql scan database: %w", err)
		}
		dbs = append(dbs, db)
	}
	return dbs, rows.Err()
}

// ListTables lists all base tables in the given database with estimated row counts and sizes.
func (e *Engine) ListTables(ctx context.Context, dbName string) ([]engine.Table, error) {
	if e.db == nil {
		return nil, errors.New("mysql: not connected")
	}
	if strings.TrimSpace(dbName) == "" {
		return nil, errors.New("mysql: database name is required")
	}

	const query = `
		SELECT
			TABLE_NAME,
			COALESCE(TABLE_ROWS, 0) AS row_count,
			COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0) AS size_bytes
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME ASC
	`

	rows, err := e.db.QueryContext(ctx, query, dbName)
	if err != nil {
		return nil, fmt.Errorf("mysql list tables (%s): %w", dbName, err)
	}
	defer rows.Close()

	var tables []engine.Table
	for rows.Next() {
		var t engine.Table
		if err := rows.Scan(&t.Name, &t.RowCount, &t.SizeBytes); err != nil {
			return nil, fmt.Errorf("mysql scan table: %w", err)
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}

// BuildDumpCommand constructs a mysqldump command for the given options.
// Password is passed via MYSQL_PWD in cmd.Env so it never appears in process arguments.
func (e *Engine) BuildDumpCommand(opts engine.DumpOptions) (*exec.Cmd, error) {
	if strings.TrimSpace(opts.Database) == "" {
		return nil, errors.New("mysql: database is required for dump")
	}

	conn := opts.Conn
	if conn.Host == "" {
		conn.Host = e.cfg.Host
	}
	if conn.Port == 0 {
		conn.Port = e.cfg.Port
		if conn.Port == 0 {
			conn.Port = 3306
		}
	}
	if conn.User == "" {
		conn.User = e.cfg.User
	}
	if conn.Password == "" {
		conn.Password = e.cfg.Password
	}

	args := []string{
		"-h", conn.Host,
		"-P", strconv.Itoa(conn.Port),
		"-u", conn.User,
	}

	if opts.SingleTransaction {
		args = append(args, "--single-transaction")
	}
	if opts.Routines {
		args = append(args, "--routines")
	}
	if opts.Triggers {
		args = append(args, "--triggers")
	} else {
		args = append(args, "--skip-triggers")
	}
	if opts.NoTablespaces {
		args = append(args, "--no-tablespaces")
	}

	switch opts.Mode {
	case engine.DumpModeSchemaOnly:
		args = append(args, "--no-data")
	case engine.DumpModeDataOnly:
		args = append(args, "--no-create-info")
	}

	args = append(args, opts.Database)
	for _, t := range opts.Tables {
		args = append(args, t.Name)
	}

	cmd := exec.Command("mysqldump", args...)
	cmd.Env = append(os.Environ(), buildEnv(conn)...)
	return cmd, nil
}

// BuildRestoreCommand constructs a mysql CLI command that reads SQL from stdin.
func (e *Engine) BuildRestoreCommand(opts engine.RestoreOptions) (*exec.Cmd, error) {
	if strings.TrimSpace(opts.Database) == "" {
		return nil, errors.New("mysql: database is required for restore")
	}

	conn := opts.Conn
	if conn.Host == "" {
		conn.Host = e.cfg.Host
	}
	if conn.Port == 0 {
		conn.Port = e.cfg.Port
		if conn.Port == 0 {
			conn.Port = 3306
		}
	}
	if conn.User == "" {
		conn.User = e.cfg.User
	}
	if conn.Password == "" {
		conn.Password = e.cfg.Password
	}

	args := []string{
		"-h", conn.Host,
		"-P", strconv.Itoa(conn.Port),
		"-u", conn.User,
		opts.Database,
	}

	cmd := exec.Command("mysql", args...)
	cmd.Env = append(os.Environ(), buildEnv(conn)...)
	return cmd, nil
}

func buildEnv(conn engine.ConnConfig) []string {
	if conn.Password != "" {
		return []string{"MYSQL_PWD=" + conn.Password}
	}
	return nil
}

// formatVersion normalizes e.g. "8.0.36-0ubuntu0.22.04.1" -> "mysql 8.0" or "11.4.2-MariaDB" -> "mariadb 11.4".
func formatVersion(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "mysql"
	}
	lower := strings.ToLower(raw)
	flavor := "mysql"
	if strings.Contains(lower, "mariadb") {
		flavor = "mariadb"
	}
	verPart := strings.SplitN(raw, "-", 2)[0]
	parts := strings.Split(verPart, ".")
	if len(parts) >= 2 {
		return fmt.Sprintf("%s %s.%s", flavor, parts[0], parts[1])
	}
	return fmt.Sprintf("%s %s", flavor, verPart)
}
