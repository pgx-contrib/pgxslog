# pgxslog

[![CI](https://github.com/pgx-contrib/pgxslog/actions/workflows/ci.yml/badge.svg)](https://github.com/pgx-contrib/pgxslog/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pgx-contrib/pgxslog?include_prereleases)](https://github.com/pgx-contrib/pgxslog/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/pgx-contrib/pgxslog.svg)](https://pkg.go.dev/github.com/pgx-contrib/pgxslog)
[![License](https://img.shields.io/github/license/pgx-contrib/pgxslog)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![pgx](https://img.shields.io/badge/pgx-v5-blue)](https://github.com/jackc/pgx)

`Logger` is a [`log/slog`](https://pkg.go.dev/log/slog) adapter for [pgx v5](https://github.com/jackc/pgx)
that routes database events through the standard structured logging pipeline.
Assign it to `tracelog.TraceLog` and control exactly which fields and events are
logged using functional `Option`s (`With*`, `Accept*`, `Ignore*`).

## Installation

```bash
go get github.com/pgx-contrib/pgxslog
```

## Usage

### Basic connection pool

`pgxslog.New` emits flat snake_case attributes (mapping pgx's `time` to
`duration` and `err` to `error`) with `WithSQL`, `WithQueryName`, and
`WithCommandTag` enabled by default, while keeping sensitive or noisy fields
(`WithArgs`, `WithPID`, `WithConnectionInfo`, `WithCaller`) off. Use
`logger.WithGroup("db")` if you want nested attributes. Events below
`slog.LevelDebug` (such as `tracelog.LogLevelTrace`) also include a
`pgx_log_level` attribute. Exported helpers `ConvertSeverity`, `ConvertArgs`,
`ConvertError`, and `ConvertAttr` expose the underlying conversions.

```go
config, err := pgxpool.ParseConfig(os.Getenv("PGX_DATABASE_URL"))
if err != nil {
    panic(err)
}

config.ConnConfig.Tracer = &tracelog.TraceLog{
    Logger: pgxslog.New(
        pgxslog.WithLogger(slog.Default().WithGroup("db")),
    ),
    LogLevel: tracelog.LogLevelInfo,
}

pool, err := pgxpool.NewWithConfig(context.Background(), config)
if err != nil {
    panic(err)
}
defer pool.Close()
```

### Customizing what is logged (`With*` options)

Pass any combination of `Option`s to `pgxslog.New`:

```go
config.ConnConfig.Tracer = &tracelog.TraceLog{
    Logger: pgxslog.New(
        pgxslog.WithLogger(slog.Default().WithGroup("db")),
        pgxslog.WithArgs(true),
        pgxslog.WithPID(true),
        pgxslog.WithConnectionInfo(true),
        pgxslog.IgnoreEvent("Acquire", "Release"),
        pgxslog.IgnoreSQLContains("SELECT 1"),
    ),
    LogLevel: tracelog.LogLevelInfo,
}
```

Available field options:

| Option | Default | Controls |
|---|---|---|
| `WithSQL(bool)` | `true` | `sql` query text |
| `WithQueryName(bool)` | `true` | `name` extracted from `-- name: <Name>` SQL comments |
| `WithCommandTag(bool)` | `true` | `command_tag`, `row_count`, `already_prepared` |
| `WithArgs(bool)` | `false` | bound `args` (with pointer values dereferenced) |
| `WithPID(bool)` | `false` | PostgreSQL backend `pid` |
| `WithConnectionInfo(bool)` | `false` | `host`, `port`, `database`, `table_name`, `column_names` |
| `WithCaller(bool)` | `false` | caller PC via `runtime.Callers` for `AddSource` handlers |

Additional configuration options:
- `WithLogger(*slog.Logger)` — base logger (defaults to `slog.Default()`).
- `WithLoggerFromContext(func(context.Context) *slog.Logger)` — per-call logger resolution (e.g., `ogenslog.GetLogger`).
- `WithErrorAttr(func(error) slog.Attr)` — how an error is logged (defaults to `ConvertError`: a PostgreSQL error without its message, any other as it is; a zero `slog.Attr` omits it).
- `WithNameRegexp(*regexp.Regexp)` — custom SQL comment name extractor (default ``^\s*--\s+name:\s+(\w+)``; `nil` is ignored).

### Errors

An error is logged as a group. The message of a PostgreSQL error may quote a
value of the query, even with `WithArgs` off, so its group has the SQLSTATE and
the names it is about, if any, and not the message:

```json
"error": {"code": "23514", "table_name": "orders", "constraint_name": "orders_total_check"}
```

Any other error has its message, which includes pgx's own: one about an argument
it cannot encode may quote it.

```json
"error": {"message": "context canceled"}
```

Use `WithErrorAttr` to log more, or less. This logs every error in full:

```go
logger := pgxslog.New(
    pgxslog.WithErrorAttr(func(err error) slog.Attr {
        return slog.Any("error", err)
    }),
)
```

### Filtering events

Filter options compose directly in `pgxslog.New`:

```go
logger := pgxslog.New(
    pgxslog.IgnoreEvent("Acquire", "Release"),
    pgxslog.AcceptMinDuration(100*time.Millisecond),
)
```

Built-in filter options: `WithFilter`, `Accept`, `Ignore`, `AcceptEvent`,
`IgnoreEvent`, `AcceptError`, `IgnoreError`, `AcceptMinDuration`,
`IgnoreSQLContains`.

`Event` carries `Level` (`tracelog.LogLevel`), `Message` (`string`), and
`Data` (`map[string]any`). Valid event message names: `"Query"`, `"Prepare"`,
`"BatchQuery"`, `"BatchClose"`, `"CopyFrom"`, `"Connect"`, `"Acquire"`,
`"Release"`.

## Development

### DevContainer

Open in VS Code with the Dev Containers extension. The environment provides Go,
PostgreSQL 18, and Nix automatically.

```
PGX_DATABASE_URL=postgres://vscode@postgres:5432/pgxslog?sslmode=disable
```

### Nix

```bash
nix develop          # enter shell with Go
go tool ginkgo run -r
```

### Run tests

```bash
# Unit tests only (no database required)
go tool ginkgo run -r

# With integration tests
export PGX_DATABASE_URL="postgres://localhost/pgxslog?sslmode=disable"
go tool ginkgo run -r
```

## License

[MIT](LICENSE)
