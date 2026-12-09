# dumpster

[Español](README.md) | **English**

> A **K9s**-style terminal UI (TUI) for taking and restoring database dumps without memorizing flags.

`dumpster` lets you connect to a database, browse its schemas and tables, pick what you want to back up with your keyboard, and run the dump with a progress bar, all from the terminal. Under the hood it uses each engine's official tools (`mysqldump`, `pg_dump`, etc.), so the result is a standard dump you can restore anywhere.

**Initially supported engines:** PostgreSQL and MySQL / MariaDB.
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

## Preview (concept)

```
┌ dumpster ─ ctx: prod-mysql (mysql 8.0) ──────────────────────────── <?> help ┐
│ Databases               │ Tables: sales                      Rows      Size  │
│ ─────────────────────── │ ────────────────────────────────────────────────── │
│   inventory             │ [x] customers                    120,430   48 MB  │
│ > sales                 │ [x] invoices                   1,204,551  612 MB  │
│   users                 │ [ ] audit_logs                18,992,004  9.1 GB  │
│                         │ [x] products                       8,211    2 MB  │
│                         │ [ ] sessions                     450,002   97 MB  │
├─────────────────────────┴────────────────────────────────────────────────────┤
│ Options: [schema+data]  [single-transaction ✓]  [routines ✓]  [gzip ✓]       │
├──────────────────────────────────────────────────────────────────────────────┤
│ <space> mark  <a> all  <d> dump  <r> restore  <o> options  </> filter        │
└──────────────────────────────────────────────────────────────────────────────┘
```

```
 Dumping: sales → sales_2026-12-09_1710.sql.gz
 ██████████████████░░░░░░░░░░░░  61%   invoices (734,012 / 1,204,551 rows)
```

---

## Features

### MVP (v0.1)

- [x] Connections to PostgreSQL and MySQL/MariaDB.
- [x] Saved contexts (like `kubeconfig`), in `~/.config/dumpster/config.yaml`.
- [x] Navigation: contexts → databases → tables.
- [x] Multi-select tables with `space`, select all with `a`.
- [x] Quick filter with `/`.
- [x] Dump options: schema only, data only, or both; gzip compression.
- [x] Dump with progress bar and live log.
- [x] Show the equivalent generated command (to learn from and reuse in scripts).

### Next versions

- [ ] Restore a dump into a context (with explicit confirmation).
- [ ] Exclude tables by pattern (`logs_*`).
- [ ] Reusable option profiles ("daily backup", "structure only").
- [ ] Connections through SSH tunnel / bastion.
- [ ] Credentials from AWS Secrets Manager, GCP Secret Manager or environment variables.
- [ ] Upload the dump straight to S3 / GCS.
- [ ] Non-interactive mode (`dumpster dump --ctx prod --tables a,b`) for CI.
- [ ] New engines: SQL Server, MongoDB, SQLite.

---

## Architecture

**Language:** Go, for a single dependency-free binary that's easy to distribute.
**TUI:** [Bubble Tea](https://github.com/charmbracelet/bubbletea) + Bubbles + Lip Gloss.

```
cmd/dumpster/        → entry point (CLI)
internal/ui/         → TUI views (contexts, databases, tables, progress)
internal/config/     → reading/writing contexts
internal/engine/     → common engine interface
internal/engine/mysql/
internal/engine/postgres/
internal/dump/       → dump execution, progress and compression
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
- **The dump** is done by the engine's official tool (`pg_dump`, `mysqldump`), invoked by `dumpster`. That keeps the dump format standard and reliable.
- **Progress** is estimated from each table's row count/size versus what has been written so far.

Adding a new engine = create `internal/engine/<engine>/` and implement `Engine`.

---

## Configuration (example)

```yaml
# ~/.config/dumpster/config.yaml
contexts:
  - name: prod-mysql
    engine: mysql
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
output_dir: ~/dumps
```

---

## Installation

### Prebuilt binaries (GitHub Releases)

Download the latest archive for macOS, Linux, or Windows from the [Releases](https://github.com/leonardovalde/dumpster/releases) page, extract `dumpster`, and move it into your `PATH`.

### Go install

```bash
go install github.com/leonardovalde/dumpster/cmd/dumpster@latest
```

### Homebrew (planned)

```bash
brew install leonardovalde/tap/dumpster
```

### Quick start

```bash
# Try the TUI right away with sample data (no database required)
dumpster --demo

# Create ~/.config/dumpster/config.yaml and start dumping real databases
dumpster init
dumpster
```

Requirements: `mysqldump` and/or `pg_dump` available in your `PATH`.

---

## Keyboard shortcuts

| Key         | Action                     |
|-------------|----------------------------|
| `↑ ↓ ← →`   | Navigate                   |
| `space`     | Mark / unmark table        |
| `a`         | Mark all                   |
| `/`         | Filter                     |
| `o`         | Dump options               |
| `d`         | Start dump                 |
| `r`         | Restore                    |
| `:ctx`      | Switch context             |
| `?`         | Help                       |
| `q`         | Quit / back                |

---

## Contributing

Contributions are welcome! Good ways to start:

1. Check issues labeled **`good first issue`**.
2. Want to add an engine? Open an issue with your proposal and follow the `Engine` interface.
3. Fork, create a branch (`feat/my-change`), and open a Pull Request.

Ground rules:

- Code formatted with `gofmt` and passing `go vet`.
- Tests for each engine's logic (CI uses Postgres and MySQL containers).
- Commits following [Conventional Commits](https://www.conventionalcommits.org/).
- Never commit credentials or real dumps.

---

## Roadmap

| Phase | Deliverable |
|-------|-------------|
| v0.1  | MVP: Postgres + MySQL, navigation, selection and dump with progress |
| v0.2  | Restore, pattern exclusion, option profiles |
| v0.3  | SSH tunnel, cloud secrets, upload to S3/GCS |
| v0.4  | Non-interactive mode for CI, new engines |

---

## License

[MIT](LICENSE)
