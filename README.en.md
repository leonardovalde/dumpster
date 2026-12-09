# dumpster

[Español](README.md) | **English**

[![Release](https://img.shields.io/github/v/release/leonardovalde/dumpster)](https://github.com/leonardovalde/dumpster/releases)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> A **K9s**-style terminal UI (TUI) for taking and restoring database dumps without memorizing flags.

![dumpster demo](docs/demo.gif)

`dumpster` lets you connect to a database, browse its databases and tables, pick what you want to back up with your keyboard, inspect the exact command that will run, and execute the dump with a progress bar and live log—all from the terminal. Under the hood it uses each engine's official tools (`mysqldump`, `pg_dump`, `mysql`, `psql`, `pg_restore`), so the result is a standard dump you can restore anywhere.

**Supported engines:** PostgreSQL and MySQL / MariaDB (plus a built-in `--demo` mode to try the TUI without a database).
**Built to grow:** adding a new engine means implementing one interface.

---

## Why?

Taking a dump looks simple until you need to:

- Dump only 3 tables out of 200.
- Dump only the schema, without data (or the other way around).
- Exclude log tables that weigh gigabytes.
- Remember whether it was `--single-transaction`, `--no-owner`, `-Fc` or `--routines`.
- Do it in Postgres today and in MySQL tomorrow, with different flags.

Today that gets solved by copying commands from a note or Stack Overflow. `dumpster` turns it into a navigable interface, just like K9s did for `kubectl`.

---

## Current Preview

### Main view (database & table browser)

```text
┌ dumpster ─ ctx: prod-mysql (mysql 8.0)  DEMO  ───────────────────────────── <?> help ┐
│ Databases           │ Tables: sales  3/5 selected • 662 MB            Rows      Size │
│ ─────────────────── │ ────────────────────────────────────────────────────────────── │
│   inventory         │ [x] customers                                120,430     48 MB │
│ > sales             │ [x] invoices                               1,204,551    612 MB │
│   users             │ [ ] audit_logs                            18,992,004    9.1 GB │
│                     │ [x] products                                   8,211      2 MB │
│                     │ [ ] sessions                                 450,002     97 MB │
├─────────────────────┴────────────────────────────────────────────────────────────────┤
│ Options:  [schema+data]  [single-transaction ✓]  [routines ✓]  [gzip ✓]              │
│ ● Connected to prod-mysql                                                            │
├──────────────────────────────────────────────────────────────────────────────────────┤
│ <space> mark  <a> all  <d> dump  <r> restore  <o> options  </> filter                │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

### Dump preview & equivalent command (`d`)

```text
  ╭──────────────────────────────────────────────────────────────────────────────────╮
  │  Dump Preview & Confirm                                                          │
  │                                                                                  │
  │  Context:  prod-mysql (mysql 8.0)                                                │
  │  Database: sales                                                                 │
  │  Tables:   3 of 5 tables (~662 MB): customers, invoices, products                │
  │  Output:   ~/dumps/sales_2026-12-09_1735.sql.gz                                  │
  │  Mode:     schema+data  Gzip: ✓                                                  │
  │                                                                                  │
  │  Equivalent command                                                              │
  │  ┌────────────────────────────────────────────────────────────────────────────┐  │
  │  │ MYSQL_PWD=$PROD_MYSQL_PASS mysqldump -h db.example.internal -P 3306 -u     │  │
  │  │ backup --single-transaction --routines --triggers sales customers          │  │
  │  │ invoices products | gzip > ~/dumps/sales_2026-12-09_1735.sql.gz            │  │
  │  └────────────────────────────────────────────────────────────────────────────┘  │
  │                                                                                  │
  │  <enter> start dump  <o> options  <esc/q> cancel                                 │
  ╰──────────────────────────────────────────────────────────────────────────────────╯
```

### Dump progress & live log

```text
  ╭──────────────────────────────────────────────────────────────────────────────────╮
  │  ⣾  Dumping: sales → sales_2026-12-09_1710.sql.gz                                │
  │                                                                                  │
  │   ████████████████████████░░░░░░░░░░░░░░░  61%   invoices (734,012 / 1,204,551   │
  │  rows)                                                                           │
  │                                                                                  │
  │   Tables: 1/3  •  Written: 401 MB (92 MB gzip)  •  Elapsed: 14.0s                │
  │                                                                                  │
  │  Live log                                                                        │
  │    [mysql] dumping table customers (120,430 rows)...                             │
  │    [mysql] finished table customers                                              │
  │    [mysql] dumping table invoices (1,204,551 rows)...                            │
  │                                                                                  │
  │  <esc/ctrl+c> cancel dump  <↑/↓> scroll log                                      │
  ╰──────────────────────────────────────────────────────────────────────────────────╯
```

---

## Installation

### 1. Prebuilt binaries (GitHub Releases)

Download the archive for your OS/architecture from [Releases](https://github.com/leonardovalde/dumpster/releases) and extract the `dumpster` binary (`dumpster.exe` on Windows):

**macOS (Apple Silicon / M1-M4):**
```bash
curl -sL https://github.com/leonardovalde/dumpster/releases/download/v0.1.0/dumpster_v0.1.0_darwin_arm64.tar.gz | tar -xz
sudo mv dumpster_v0.1.0_darwin_arm64/dumpster /usr/local/bin/
```

**macOS (Intel):**
```bash
curl -sL https://github.com/leonardovalde/dumpster/releases/download/v0.1.0/dumpster_v0.1.0_darwin_amd64.tar.gz | tar -xz
sudo mv dumpster_v0.1.0_darwin_amd64/dumpster /usr/local/bin/
```

**Linux (x86_64):**
```bash
curl -sL https://github.com/leonardovalde/dumpster/releases/download/v0.1.0/dumpster_v0.1.0_linux_amd64.tar.gz | tar -xz
sudo mv dumpster_v0.1.0_linux_amd64/dumpster /usr/local/bin/
```

**Linux (ARM64):**
```bash
curl -sL https://github.com/leonardovalde/dumpster/releases/download/v0.1.0/dumpster_v0.1.0_linux_arm64.tar.gz | tar -xz
sudo mv dumpster_v0.1.0_linux_arm64/dumpster /usr/local/bin/
```

**Windows (x86_64):**
Download `dumpster_v0.1.0_windows_amd64.zip` from [Releases](https://github.com/leonardovalde/dumpster/releases), unzip it, and run `dumpster.exe`.

### 2. Via Go

```bash
go install github.com/leonardovalde/dumpster/cmd/dumpster@latest
```

### Requirements for real databases

- `mysqldump` (and `mysql` for restore) in your `PATH` when using MySQL / MariaDB.
- `pg_dump` (and `psql` / `pg_restore` for restore) in your `PATH` when using PostgreSQL.
- *No database or external tools are required to run `dumpster --demo`.*

---

## How to use

### Option A: Try it right away in demo mode (no database needed)

```bash
dumpster --demo
```

Launches the TUI with two sample contexts (`prod-mysql` and `local-pg`), realistic tables, and simulated dumps writing real `.sql.gz` output.

### Option B: Connect your real databases

**1. Generate a starter config file:**

```bash
dumpster init
```

This creates `~/.config/dumpster/config.yaml` (with `0600` permissions):

```yaml
# ~/.config/dumpster/config.yaml
contexts:
  - name: prod-mysql
    engine: mysql          # mysql | mariadb | postgres
    host: db.example.internal
    port: 3306
    user: backup
    password_env: PROD_MYSQL_PASS   # never in plain text
  - name: local-pg
    engine: postgres
    host: localhost
    port: 5432
    user: postgres
    password_env: PGPASSWORD
    database: postgres     # optional: initial maintenance DB
    sslmode: disable       # optional: disable, require, verify-full, etc.
output_dir: ~/dumps
```

**2. Export your password environment variables:**

`dumpster` never stores plaintext passwords or passes them in CLI flags (where `ps` could expose them); credentials are always injected via environment variables (`MYSQL_PWD` / `PGPASSWORD`).

```bash
export PROD_MYSQL_PASS="your-mysql-password"
export PGPASSWORD="your-postgres-password"
```

**3. Launch `dumpster`:**

```bash
# Open the first configured context
dumpster

# Jump straight into a specific context
dumpster --ctx local-pg

# Use a custom config file
dumpster --config ./my-config.yaml
```

### Typical workflow inside the TUI

1. **Browse:** move through databases on the left (`↑`/`↓`), then switch to the tables pane with `→` or `Tab`.
2. **Filter & select:** press `/` to filter tables live, `space` to mark/unmark individual tables, or `a` to toggle all visible tables. *(If no tables are marked, the entire database is dumped).*
3. **Configure options (`o`):**
   - **Shared:** mode (`schema+data`, `schema-only`, `data-only`) and `gzip` compression.
   - **MySQL / MariaDB:** `--single-transaction`, `--routines`, `--triggers`, `--no-tablespaces`.
   - **PostgreSQL:** `--no-owner`, `--no-privileges`, `--clean`, format (`plain` SQL or `custom` `.dump`).
4. **Inspect & run (`d`):** review the summary, output path (`~/dumps/<db>_YYYY-MM-DD_HHMM.sql.gz`), and the **copyable equivalent shell command**. Press `Enter` to start, or `Esc`/`Ctrl+C` to cancel cleanly (partial files are removed automatically).
5. **Switch contexts (`:ctx`):** press `:`, type `ctx`, and hit `Enter` to switch between MySQL and PostgreSQL servers without leaving `dumpster`.
6. **Restore a dump (`r`):** enter the path to a `.sql`, `.sql.gz`, or `.dump` file, review the equivalent restore command, and type the exact target database name to confirm before running.

---

## CLI commands & flags

| Command / Flag | Description |
|---|---|
| `dumpster` | Start the TUI using `~/.config/dumpster/config.yaml` |
| `dumpster --demo` | Start the TUI with built-in sample data (no database required) |
| `dumpster --ctx <name>` | Start directly in the named context |
| `dumpster --config <path>` | Use a custom configuration file |
| `dumpster init [--config <path>] [--force]` | Write a starter `config.yaml` |
| `dumpster version` / `-v` | Print version information |
| `dumpster help` / `-h` | Show CLI help |

---

## Keyboard shortcuts

| Key | Action |
|---|---|
| `↑ ↓` or `k j` | Move up / down |
| `← →` or `h l` / `Tab` | Switch focus between Databases and Tables |
| `space` | Mark / unmark table |
| `a` | Mark / unmark all visible tables |
| `/` | Live filter databases or tables (`Esc` clears filter) |
| `o` | Open dump options modal |
| `d` | Preview equivalent command and start dump |
| `r` | Restore dump into selected database (with confirmation) |
| `:` | K9s-style command bar (`:ctx`, `:options`, `:dump`, `:restore`, `:help`, `:q`) |
| `?` | Open shortcut help |
| `q` / `Esc` | Back / quit |

---

## Features

### MVP (v0.1) — shipped

- [x] Connections to PostgreSQL and MySQL / MariaDB.
- [x] Saved contexts (like `kubeconfig`), in `~/.config/dumpster/config.yaml`.
- [x] Navigation: contexts → databases → tables.
- [x] Multi-select tables with `space`, select all with `a`.
- [x] Quick filter with `/`.
- [x] Dump options: schema only, data only, or both; `gzip` compression and engine-specific flags.
- [x] Dump with progress bar, live metrics, and scrollable log.
- [x] Equivalent generated command preview (with secrets safely masked).
- [x] Dump restore (`.sql`, `.sql.gz`, `.dump`) with explicit database-name confirmation.
- [x] Built-in `--demo` mode to explore the TUI without a database.

### Next versions

- [ ] Exclude tables by pattern (`logs_*`).
- [ ] Reusable option profiles ("daily backup", "structure only").
- [ ] Connections through SSH tunnel / bastion.
- [ ] Credentials from AWS Secrets Manager or GCP Secret Manager.
- [ ] Upload dumps straight to S3 / GCS.
- [ ] Non-interactive mode (`dumpster dump --ctx prod --tables a,b`) for CI.
- [ ] Official Homebrew tap (`brew install leonardovalde/tap/dumpster`).
- [ ] New engines: SQL Server, MongoDB, SQLite.

---

## Architecture

**Language:** Go, for a single dependency-free binary that's easy to distribute.
**TUI:** [Bubble Tea](https://github.com/charmbracelet/bubbletea) + Bubbles + Lip Gloss.

```text
cmd/dumpster/            → entry point (CLI)
internal/ui/             → TUI views (browser, contexts, options, progress, restore, help)
internal/config/         → reading/writing and validating YAML contexts
internal/engine/         → common engine interface and registry
internal/engine/mysql/   → MySQL / MariaDB engine (go-sql-driver/mysql + mysqldump/mysql)
internal/engine/postgres/→ PostgreSQL engine (pgx/v5 + pg_dump/psql/pg_restore)
internal/engine/demo/    → simulated engine for `dumpster --demo`
internal/dump/           → dump/restore execution, gzip streaming and progress tracking
```

### Engine interface

Every engine implements the same interface, so the UI doesn't care whether it's talking to Postgres or MySQL:

```go
type Engine interface {
    Name() string
    Connect(ctx context.Context, cfg ConnConfig) error
    ListDatabases(ctx context.Context) ([]Database, error)
    ListTables(ctx context.Context, db string) ([]Table, error)
    BuildDumpCommand(opts DumpOptions) (*exec.Cmd, error)
    BuildRestoreCommand(opts RestoreOptions) (*exec.Cmd, error)
}
```

- **Metadata listing** uses the native Go driver (`pgx`, `go-sql-driver/mysql`).
- **Dumps and restores** are executed by the engine's official tools (`pg_dump`, `mysqldump`, `psql`, `pg_restore`, `mysql`), keeping formats standard and reliable.
- **Progress** is estimated in real time from the SQL stream written against the selected tables' estimated size and row counts.

Adding a new engine = create `internal/engine/<engine>/`, implement `Engine`, and register it with `engine.Register(...)`.

---

## Contributing

Contributions are welcome! Good ways to start:

1. Check issues labeled **`good first issue`**.
2. Want to add an engine? Open an issue with your proposal and follow the `Engine` interface.
3. Fork, create a branch (`feat/my-change`), and open a Pull Request.

Ground rules:

- Code formatted with `gofmt` and passing `go vet ./...`.
- Tests passing with `go test -race ./...`.
- Commits following [Conventional Commits](https://www.conventionalcommits.org/).
- Never commit credentials or real dumps.

---

## Roadmap

| Phase | Deliverable |
|---|---|
| v0.1 | MVP: Postgres + MySQL, navigation, selection, dump with progress, restore with confirmation, `--demo` mode |
| v0.2 | Pattern exclusion, reusable option profiles, Homebrew formula |
| v0.3 | SSH tunnel, cloud secrets (AWS/GCP), upload to S3/GCS |
| v0.4 | Non-interactive mode for CI, new engines (SQL Server, MongoDB, SQLite) |

---

## License

[MIT](LICENSE)
