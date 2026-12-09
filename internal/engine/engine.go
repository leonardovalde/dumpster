package engine

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"sync"
)

// Engine is the common interface implemented by every supported database engine.
// Adding a new engine means creating internal/engine/<engine>/ and implementing Engine.
type Engine interface {
	Name() string
	Connect(ctx context.Context, cfg ConnConfig) error
	ListDatabases(ctx context.Context) ([]Database, error)
	ListTables(ctx context.Context, db string) ([]Table, error)
	BuildDumpCommand(opts DumpOptions) (*exec.Cmd, error)
	BuildRestoreCommand(opts RestoreOptions) (*exec.Cmd, error)
}

// Closer is optionally implemented by engines that hold open network connections.
type Closer interface {
	Close() error
}

// Versioner is optionally implemented by engines that can report their server version.
type Versioner interface {
	ServerVersion() string
}

// StreamSimulator is optionally implemented by demo/mock engines to stream synthetic
// SQL output without invoking external CLI binaries.
type StreamSimulator interface {
	SimulateDump(ctx context.Context, opts DumpOptions, tables []Table, w io.Writer, logFn func(string)) error
}

// ConnConfig holds connection parameters passed to Engine.Connect and command builders.
type ConnConfig struct {
	Host        string
	Port        int
	User        string
	Password    string
	PasswordEnv string
	Database    string
	SSLMode     string
}

// Database represents a logical database on the server.
type Database struct {
	Name       string
	SizeBytes  int64
	TableCount int
}

// Table represents a table inside a database.
type Table struct {
	Schema    string
	Name      string
	RowCount  int64
	SizeBytes int64
}

// DisplayName returns the table name, prefixed with schema when non-empty and not "public".
func (t Table) DisplayName() string {
	if t.Schema != "" && t.Schema != "public" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

// QualifiedName returns schema.name when Schema is set, otherwise Name.
func (t Table) QualifiedName() string {
	if t.Schema != "" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

// DumpMode controls whether schema, data, or both are included in the dump.
type DumpMode string

const (
	DumpModeBoth       DumpMode = "schema+data"
	DumpModeSchemaOnly DumpMode = "schema-only"
	DumpModeDataOnly   DumpMode = "data-only"
)

// NextDumpMode cycles through DumpMode values for UI toggles.
func (m DumpMode) Next() DumpMode {
	switch m {
	case DumpModeBoth:
		return DumpModeSchemaOnly
	case DumpModeSchemaOnly:
		return DumpModeDataOnly
	default:
		return DumpModeBoth
	}
}

// DumpOptions configures how a dump command is constructed and executed.
type DumpOptions struct {
	Conn     ConnConfig
	Database string
	Tables   []Table // empty means entire database
	Mode     DumpMode
	Gzip     bool

	// MySQL / MariaDB flags
	SingleTransaction bool
	Routines          bool
	Triggers          bool
	NoTablespaces     bool

	// PostgreSQL flags
	NoOwner      bool
	NoPrivileges bool
	Clean        bool
	Format       string // "plain" (default) or "custom"
}

// DefaultDumpOptions returns sensible defaults for a given engine.
func DefaultDumpOptions(engineName string) DumpOptions {
	opts := DumpOptions{
		Mode:              DumpModeBoth,
		Gzip:              true,
		SingleTransaction: true,
		Routines:          true,
		Triggers:          true,
		NoOwner:           true,
		NoPrivileges:      false,
		Clean:             false,
		Format:            "plain",
	}
	if strings.Contains(engineName, "postgres") {
		opts.Format = "plain"
	}
	return opts
}

// RestoreOptions configures how a restore command is constructed and executed.
type RestoreOptions struct {
	Conn     ConnConfig
	Database string
	FilePath string
	Gzip     bool
	Format   string // "plain" or "custom"
}

// Close closes the engine if it implements Closer.
func Close(e Engine) error {
	if c, ok := e.(Closer); ok {
		return c.Close()
	}
	return nil
}

// Version returns the reported server version if the engine implements Versioner.
func Version(e Engine) string {
	if v, ok := e.(Versioner); ok {
		if ver := v.ServerVersion(); ver != "" {
			return ver
		}
	}
	return e.Name()
}

// Factory creates a new Engine instance.
type Factory func() Engine

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
)

// Register adds an engine factory to the global registry.
func Register(name string, f Factory) {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[strings.ToLower(name)] = f
}

// New instantiates a registered engine by name.
func New(name string) (Engine, error) {
	registryMu.RLock()
	f, ok := registry[strings.ToLower(name)]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported engine %q (supported: %s)", name, strings.Join(Supported(), ", "))
	}
	return f(), nil
}

// Supported returns the sorted list of registered engine names.
func Supported() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for k := range registry {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// ShellQuote wraps an argument in single quotes when needed for display in a shell command.
func ShellQuote(arg string) string {
	if arg == "" {
		return "''"
	}
	safe := true
	for _, r := range arg {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@') {
			safe = false
			break
		}
	}
	if safe {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
}
