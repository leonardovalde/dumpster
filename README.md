# dumpster

**Español** | [English](README.en.md)

[![Release](https://img.shields.io/github/v/release/leonardovalde/dumpster)](https://github.com/leonardovalde/dumpster/releases)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> Una interfaz de terminal (TUI) estilo **K9s** para hacer y restaurar dumps de bases de datos sin memorizar flags.

![Demo de dumpster](docs/demo.gif)

`dumpster` te permite conectarte a una base de datos, explorar sus bases y tablas, elegir con el teclado qué quieres respaldar, revisar el comando exacto que se va a ejecutar y correr el dump con barra de progreso y log en vivo, todo desde la terminal. Por debajo utiliza las herramientas oficiales de cada motor (`mysqldump`, `pg_dump`, `mysql`, `psql`, `pg_restore`), por lo que el resultado es un dump estándar que puedes restaurar en cualquier lugar.

**Motores soportados:** PostgreSQL y MySQL / MariaDB (más un modo `--demo` integrado para probar la TUI sin base de datos).
**Pensado para crecer:** agregar un nuevo motor significa implementar una sola interfaz.

---

## ¿Por qué?

Hacer un dump parece sencillo hasta que necesitas:

- Hacer dump de solo 3 tablas entre 200.
- Hacer dump solo del esquema, sin datos (o al revés).
- Excluir tablas de logs que pesan gigabytes.
- Recordar si era `--single-transaction`, `--no-owner`, `-Fc` o `--routines`.
- Hacerlo hoy en Postgres y mañana en MySQL, con flags distintos.

Hoy eso se resuelve copiando comandos desde una nota o Stack Overflow. `dumpster` lo convierte en una interfaz navegable, igual que K9s lo hizo con `kubectl`.

---

## Así se ve actualmente

### Vista principal (explorador de bases y tablas)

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

### Vista previa del dump y comando equivalente (`d`)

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

### Progreso del dump y log en vivo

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

## Instalación

### 1. Binarios precompilados (GitHub Releases)

Descarga el archivo para tu sistema operativo desde [Releases](https://github.com/leonardovalde/dumpster/releases) y extrae el binario `dumpster` (o `dumpster.exe` en Windows):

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
Descarga `dumpster_v0.1.0_windows_amd64.zip` desde [Releases](https://github.com/leonardovalde/dumpster/releases), descomprímelo y ejecuta `dumpster.exe`.

### 2. Con Go

```bash
go install github.com/leonardovalde/dumpster/cmd/dumpster@latest
```

### Requisitos para bases de datos reales

- `mysqldump` (y `mysql` para restaurar) en tu `PATH` si usas MySQL / MariaDB.
- `pg_dump` (y `psql` / `pg_restore` para restaurar) en tu `PATH` si usas PostgreSQL.
- *No se requiere ninguna herramienta ni base de datos para usar `dumpster --demo`.*

---

## Cómo usarlo

### Opción A: Probarlo al instante en modo demo (sin base de datos)

```bash
dumpster --demo
```

Esto abre la TUI con dos contextos de ejemplo (`prod-mysql` y `local-pg`), tablas realistas y simulación de dumps con compresión `.sql.gz` real.

### Opción B: Conectar tus bases de datos reales

**1. Genera el archivo de configuración inicial:**

```bash
dumpster init
```

Esto crea `~/.config/dumpster/config.yaml` (con permisos `0600`):

```yaml
# ~/.config/dumpster/config.yaml
contexts:
  - name: prod-mysql
    engine: mysql          # mysql | mariadb | postgres
    host: db.example.internal
    port: 3306
    user: backup
    password_env: PROD_MYSQL_PASS   # nunca en texto plano
  - name: local-pg
    engine: postgres
    host: localhost
    port: 5432
    user: postgres
    password_env: PGPASSWORD
    database: postgres     # opcional: DB inicial de conexión
    sslmode: disable       # opcional: disable, require, verify-full, etc.
output_dir: ~/dumps
```

**2. Exporta las contraseñas en variables de entorno:**

`dumpster` nunca guarda contraseñas en texto plano ni las pasa como argumentos visibles en `ps`; siempre se inyectan vía entorno (`MYSQL_PWD` / `PGPASSWORD`).

```bash
export PROD_MYSQL_PASS="tu-password-mysql"
export PGPASSWORD="tu-password-postgres"
```

**3. Lanza `dumpster`:**

```bash
# Abre el primer contexto configurado
dumpster

# Abre directamente un contexto específico
dumpster --ctx local-pg

# Usa un archivo de configuración alternativo
dumpster --config ./mi-config.yaml
```

### Flujo de trabajo dentro de la TUI

1. **Explora:** muévete entre bases de datos en el panel izquierdo (`↑`/`↓`) y salta al panel de tablas con `→` o `Tab`.
2. **Filtra y selecciona:** pulsa `/` para filtrar tablas por nombre, `space` para marcar/desmarcar tablas específicas o `a` para marcar/desmarcar todas las visibles. *(Si no marcas ninguna tabla, el dump incluirá toda la base de datos).*
3. **Ajusta opciones (`o`):**
   - **Comunes:** modo (`schema+data`, `schema-only`, `data-only`) y compresión `gzip`.
   - **MySQL / MariaDB:** `--single-transaction`, `--routines`, `--triggers`, `--no-tablespaces`.
   - **PostgreSQL:** `--no-owner`, `--no-privileges`, `--clean`, formato (`plain` SQL o `custom` `.dump`).
4. **Revisa y ejecuta (`d`):** verás el resumen, la ruta de salida (`~/dumps/<db>_YYYY-MM-DD_HHMM.sql.gz`) y el **comando equivalente listo para copiar**. Pulsa `Enter` para iniciar y `Esc`/`Ctrl+C` si necesitas cancelar (los archivos parciales se limpian automáticamente).
5. **Cambia de contexto (`:ctx`):** pulsa `:`, escribe `ctx` y presiona `Enter` para alternar entre servidores MySQL y PostgreSQL sin salir de `dumpster`.
6. **Restaura un dump (`r`):** ingresa la ruta del archivo `.sql`, `.sql.gz` o `.dump`, revisa el comando equivalente y escribe el nombre exacto de la base destino como confirmación explícita antes de ejecutar.

---

## Comandos y flags del CLI

| Comando / Flag | Descripción |
|---|---|
| `dumpster` | Inicia la TUI cargando `~/.config/dumpster/config.yaml` |
| `dumpster --demo` | Inicia la TUI con datos simulados (sin base de datos) |
| `dumpster --ctx <nombre>` | Inicia conectado directamente al contexto indicado |
| `dumpster --config <ruta>` | Usa un archivo de configuración personalizado |
| `dumpster init [--config <ruta>] [--force]` | Crea un `config.yaml` de ejemplo |
| `dumpster version` / `-v` | Muestra la versión instalada |
| `dumpster help` / `-h` | Muestra la ayuda del CLI |

---

## Atajos de teclado

| Tecla | Acción |
|---|---|
| `↑ ↓` o `k j` | Navegar hacia arriba / abajo |
| `← →` o `h l` / `Tab` | Cambiar foco entre Databases y Tables |
| `space` | Marcar / desmarcar tabla |
| `a` | Marcar / desmarcar todas las tablas visibles |
| `/` | Filtrar bases o tablas en vivo (`Esc` limpia el filtro) |
| `o` | Abrir modal de opciones de dump |
| `d` | Previsualizar comando equivalente e iniciar dump |
| `r` | Restaurar dump en la base seleccionada (con confirmación) |
| `:` | Barra de comandos estilo K9s (`:ctx`, `:options`, `:dump`, `:restore`, `:help`, `:q`) |
| `?` | Abrir ayuda de atajos |
| `q` / `Esc` | Volver / salir |

---

## Funcionalidades

### MVP (v0.1) — disponible

- [x] Conexiones a PostgreSQL y MySQL / MariaDB.
- [x] Contextos guardados (estilo `kubeconfig`) en `~/.config/dumpster/config.yaml`.
- [x] Navegación: contextos → bases de datos → tablas.
- [x] Selección múltiple de tablas con `space`, seleccionar todas con `a`.
- [x] Filtro rápido con `/`.
- [x] Opciones de dump: solo esquema, solo datos o ambos; compresión `gzip` y flags por motor.
- [x] Dump con barra de progreso, métricas en vivo y log desplazable.
- [x] Vista previa del comando equivalente generado (sin exponer contraseñas).
- [x] Restauración de dumps (`.sql`, `.sql.gz`, `.dump`) con confirmación explícita del nombre de la base.
- [x] Modo `--demo` integrado para probar la interfaz sin base de datos.

### Próximas versiones

- [ ] Excluir tablas por patrón (`logs_*`).
- [ ] Perfiles de opciones reutilizables ("respaldo diario", "solo estructura").
- [ ] Conexiones por túnel SSH / bastión.
- [ ] Credenciales desde AWS Secrets Manager o GCP Secret Manager.
- [ ] Subir el dump directamente a S3 / GCS.
- [ ] Modo no interactivo (`dumpster dump --ctx prod --tables a,b`) para CI.
- [ ] Fórmula oficial de Homebrew (`brew install leonardovalde/tap/dumpster`).
- [ ] Nuevos motores: SQL Server, MongoDB, SQLite.

---

## Arquitectura

**Lenguaje:** Go, para un único binario sin dependencias fácil de distribuir.
**TUI:** [Bubble Tea](https://github.com/charmbracelet/bubbletea) + Bubbles + Lip Gloss.

```text
cmd/dumpster/            → punto de entrada (CLI)
internal/ui/             → vistas TUI (explorador, contextos, opciones, progreso, restore, ayuda)
internal/config/         → lectura/escritura y validación de contextos YAML
internal/engine/         → interfaz común de motores y registro
internal/engine/mysql/   → motor MySQL / MariaDB (go-sql-driver/mysql + mysqldump/mysql)
internal/engine/postgres/→ motor PostgreSQL (pgx/v5 + pg_dump/psql/pg_restore)
internal/engine/demo/    → motor simulado para `dumpster --demo`
internal/dump/           → ejecución de dumps/restores, compresión gzip y cálculo de progreso
```

### Interfaz de motor

Cada motor implementa la misma interfaz, para que la UI no dependa de si habla con Postgres o MySQL:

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

- **Listado de metadatos:** usa el driver nativo de Go (`pgx`, `go-sql-driver/mysql`).
- **Dump y restore:** los realizan las herramientas oficiales (`pg_dump`, `mysqldump`, `psql`, `pg_restore`, `mysql`), manteniendo un formato estándar y confiable.
- **Progreso:** se estima en tiempo real a partir del flujo SQL escrito y el tamaño/filas de las tablas seleccionadas.

Agregar un nuevo motor = crear `internal/engine/<engine>/`, implementar `Engine` y registrarlo con `engine.Register(...)`.

---

## Contribuir

¡Las contribuciones son bienvenidas!

1. Revisa los issues etiquetados como **`good first issue`**.
2. ¿Quieres agregar un motor? Abre un issue con tu propuesta y sigue la interfaz `Engine`.
3. Haz fork, crea una rama (`feat/mi-cambio`) y abre un Pull Request.

Reglas básicas:

- Código formateado con `gofmt` y pasando `go vet ./...`.
- Tests pasando con `go test -race ./...`.
- Commits siguiendo [Conventional Commits](https://www.conventionalcommits.org/).
- Nunca subir credenciales ni dumps reales.

---

## Roadmap

| Fase | Entregable |
|---|---|
| v0.1 | MVP: Postgres + MySQL, navegación, selección, dump con progreso, restore con confirmación y modo `--demo` |
| v0.2 | Exclusión por patrón, perfiles de opciones y fórmula Homebrew |
| v0.3 | Túnel SSH, secretos en la nube (AWS/GCP), subida a S3/GCS |
| v0.4 | Modo no interactivo para CI, nuevos motores (SQL Server, MongoDB, SQLite) |

---

## Licencia

[MIT](LICENSE)
