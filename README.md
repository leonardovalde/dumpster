# dumpster

**Español** | [English](README.en.md)

> Una interfaz de terminal (TUI) estilo **K9s** para hacer y restaurar dumps de bases de datos sin memorizar flags.

`dumpster` te permite conectarte a una base de datos, explorar sus esquemas y tablas, elegir con el teclado qué quieres respaldar y ejecutar el dump con barra de progreso, todo desde la terminal. Por debajo utiliza las herramientas oficiales de cada motor (`mysqldump`, `pg_dump`, etc.), por lo que el resultado es un dump estándar que puedes restaurar en cualquier lugar.

**Motores soportados inicialmente:** PostgreSQL y MySQL / MariaDB.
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

## Vista previa (concepto)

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

## Funcionalidades

### MVP (v0.1)

- [x] Conexiones a PostgreSQL y MySQL/MariaDB.
- [x] Contextos guardados (estilo `kubeconfig`), en `~/.config/dumpster/config.yaml`.
- [x] Navegación: contextos → bases de datos → tablas.
- [x] Selección múltiple de tablas con `space`, seleccionar todo con `a`.
- [x] Filtro rápido con `/`.
- [x] Opciones de dump: solo esquema, solo datos o ambos; compresión gzip.
- [x] Dump con barra de progreso y log en vivo.
- [x] Mostrar el comando equivalente generado (para aprender y reutilizar en scripts).

### Próximas versiones

- [ ] Restaurar un dump en un contexto (con confirmación explícita).
- [ ] Excluir tablas por patrón (`logs_*`).
- [ ] Perfiles de opciones reutilizables ("respaldo diario", "solo estructura").
- [ ] Conexiones por túnel SSH / bastión.
- [ ] Credenciales desde AWS Secrets Manager, GCP Secret Manager o variables de entorno.
- [ ] Subir el dump directamente a S3 / GCS.
- [ ] Modo no interactivo (`dumpster dump --ctx prod --tables a,b`) para CI.
- [ ] Nuevos motores: SQL Server, MongoDB, SQLite.

---

## Arquitectura

**Lenguaje:** Go, para un único binario sin dependencias fácil de distribuir.
**TUI:** [Bubble Tea](https://github.com/charmbracelet/bubbletea) + Bubbles + Lip Gloss.

```
cmd/dumpster/        → punto de entrada (CLI)
internal/ui/         → vistas TUI (contextos, bases de datos, tablas, progreso)
internal/config/     → lectura/escritura de contextos
internal/engine/     → interfaz común de motores
internal/engine/mysql/
internal/engine/postgres/
internal/dump/       → ejecución de dumps, progreso y compresión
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

- **Listado de metadatos** usa el driver nativo de Go (`pgx`, `go-sql-driver/mysql`).
- **El dump** lo realiza la herramienta oficial del motor (`pg_dump`, `mysqldump`), invocada por `dumpster`. Así el formato del dump sigue siendo estándar y confiable.
- **El progreso** se estima a partir del número de filas/tamaño de cada tabla frente a lo escrito hasta el momento.

Agregar un nuevo motor = crear `internal/engine/<engine>/` e implementar `Engine`.

---

## Configuración (ejemplo)

```yaml
# ~/.config/dumpster/config.yaml
contexts:
  - name: prod-mysql
    engine: mysql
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
output_dir: ~/dumps
```

---

## Instalación

### Binarios precompilados (GitHub Releases)

Descarga el archivo correspondiente a macOS, Linux o Windows desde la página de [Releases](https://github.com/leonardovalde/dumpster/releases), descomprime `dumpster` y muévelo a una carpeta en tu `PATH`.

### Go install

```bash
go install github.com/leonardovalde/dumpster/cmd/dumpster@latest
```

### Homebrew (planificada)

```bash
brew install leonardovalde/tap/dumpster
```

### Inicio rápido

```bash
# Prueba la TUI de inmediato con datos de ejemplo (sin base de datos)
dumpster --demo

# Crea ~/.config/dumpster/config.yaml y conecta tus bases de datos
dumpster init
dumpster
```

Requisitos: `mysqldump` y/o `pg_dump` disponibles en tu `PATH`.

---

## Atajos de teclado

| Tecla       | Acción                     |
|-------------|----------------------------|
| `↑ ↓ ← →`   | Navegar                    |
| `space`     | Marcar / desmarcar tabla   |
| `a`         | Marcar todas               |
| `/`         | Filtrar                    |
| `o`         | Opciones de dump           |
| `d`         | Iniciar dump               |
| `r`         | Restaurar                  |
| `:ctx`      | Cambiar contexto           |
| `?`         | Ayuda                      |
| `q`         | Salir / volver             |

---

## Contribuir

¡Las contribuciones son bienvenidas! Buenas formas de empezar:

1. Revisa los issues etiquetados como **`good first issue`**.
2. ¿Quieres agregar un motor? Abre un issue con tu propuesta y sigue la interfaz `Engine`.
3. Haz fork, crea una rama (`feat/mi-cambio`) y abre un Pull Request.

Reglas básicas:

- Código formateado con `gofmt` y pasando `go vet`.
- Tests para la lógica de cada motor (CI usa contenedores de Postgres y MySQL).
- Commits siguiendo [Conventional Commits](https://www.conventionalcommits.org/).
- Nunca subir credenciales ni dumps reales.

---

## Roadmap

| Fase  | Entregable |
|-------|------------|
| v0.1  | MVP: Postgres + MySQL, navegación, selección y dump con progreso |
| v0.2  | Restore, exclusión por patrón, perfiles de opciones |
| v0.3  | Túnel SSH, secretos en la nube, subida a S3/GCS |
| v0.4  | Modo no interactivo para CI, nuevos motores |

---

## Licencia

[MIT](LICENSE)
