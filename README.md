# pgxslog

[![CI](https://github.com/pgx-contrib/pgxslog/actions/workflows/ci.yml/badge.svg)](https://github.com/pgx-contrib/pgxslog/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pgx-contrib/pgxslog?include_prereleases)](https://github.com/pgx-contrib/pgxslog/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/pgx-contrib/pgxslog.svg)](https://pkg.go.dev/github.com/pgx-contrib/pgxslog)
[![License](https://img.shields.io/github/license/pgx-contrib/pgxslog)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![pgx](https://img.shields.io/badge/pgx-v5-blue)](https://github.com/jackc/pgx)

`Logger` is a [`log/slog`](https://pkg.go.dev/log/slog) adapter for [pgx v5](https://github.com/jackc/pgx)
that routes database events through the standard structured logging pipeline.
Assign it to `tracelog.TraceLog` and control exactly which fields and events are
logged using `Config` (`With*` flags) and `Filters`.

## Installation

```bash
go get github.com/pgx-contrib/pgxslog
```

## Usage

### Basic connection pool

`pgxslog.New` uses `DefaultConfig()`, which emits flat snake_case attributes
with `WithSQL`, `WithQueryName`, and `WithCommandTag` enabled, while keeping
sensitive or noisy fields (`WithArgs`, `WithPID`, `WithConnectionInfo`,
`WithCaller`) off by default. Use `logger.WithGroup("db")` if you want nested
attributes.

```go
config, err := pgxpool.ParseConfig(os.Getenv("PGX_DATABASE_URL"))
if err != nil {
    panic(err)
}

config.ConnConfig.Tracer = &tracelog.TraceLog{
    Logger:   pgxslog.New(slog.Default().WithGroup("db")),
    LogLevel: tracelog.LogLevelInfo,
}

pool, err := pgxpool.NewWithConfig(context.Background(), config)
if err != nil {
    panic(err)
}
defer pool.Close()
```

### Customizing what is logged (`Config` and `With*` flags)

Start from `DefaultConfig()` or build a `Config` directly with `NewWithConfig`:

```go
cfg := pgxslog.DefaultConfig()
cfg.WithArgs = true
cfg.WithPID = true
cfg.WithConnectionInfo = true
cfg.Filters = []pgxslog.Filter{
    pgxslog.IgnoreEvent("Acquire", "Release"),
    pgxslog.IgnoreSQLContains("SELECT 1"),
}

config.ConnConfig.Tracer = &tracelog.TraceLog{
    Logger:   pgxslog.NewWithConfig(slog.Default().WithGroup("db"), cfg),
    LogLevel: tracelog.LogLevelInfo,
}
```

Available `With*` flags:

| Flag | Default | Controls |
|---|---|---|
| `WithSQL` | `true` | `sql` query text |
| `WithQueryName` | `true` | `name` extracted from `-- name: <Name>` SQL comments |
| `WithCommandTag` | `true` | `command_tag`, `row_count`, `already_prepared` |
| `WithArgs` | `false` | bound `args` (with pointer values dereferenced) |
| `WithPID` | `false` | PostgreSQL backend `pid` |
| `WithConnectionInfo` | `false` | `host`, `port`, `database`, `table_name`, `column_names` |
| `WithCaller` | `false` | caller PC via `runtime.Callers` for `AddSource` handlers |

### Filtering events

Use `NewWithFilters` or `Config.Filters` to control which events are logged:

```go
logger := pgxslog.NewWithFilters(
    slog.Default(),
    pgxslog.IgnoreEvent("Acquire", "Release"),
    pgxslog.AcceptMinDuration(100*time.Millisecond),
)
```

Built-in filters: `Accept`, `Ignore`, `AcceptEvent`, `IgnoreEvent`,
`AcceptError`, `IgnoreError`, `AcceptMinDuration`, `IgnoreSQLContains`.

### Per-request logger via context

If your application stores a request-scoped `*slog.Logger` in `context.Context`,
provide `LoggerFromContext`:

```go
cfg := pgxslog.DefaultConfig()
cfg.LoggerFromContext = func(ctx context.Context) *slog.Logger {
    return myctx.Logger(ctx)
}

logger := pgxslog.NewWithConfig(slog.Default(), cfg)
```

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
