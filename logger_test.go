package pgxslog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/tracelog"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pgx-contrib/pgxslog"
)

// testHandler captures log records for assertions.
type testHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *testHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *testHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

func (h *testHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *testHandler) WithGroup(string) slog.Handler      { return h }

func (h *testHandler) Reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = h.records[:0]
}

// disabledAtDebugHandler rejects messages at or below Debug level.
type disabledAtDebugHandler struct {
	testHandler
}

func (h *disabledAtDebugHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level > slog.LevelDebug
}

// findAttr walks the top-level attrs of a record for the given key.
func findAttr(r slog.Record, key string) *slog.Attr {
	var result *slog.Attr
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			cp := a
			result = &cp
			return false
		}
		return true
	})
	return result
}

// countAttr counts occurrences of a top-level attr key in a record.
func countAttr(r slog.Record, key string) int {
	count := 0
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			count++
		}
		return true
	})
	return count
}

var _ = Describe("pgxslog unit tests", func() {

	// -----------------------------------------------------------------------
	Describe("ConvertSeverity()", func() {
		DescribeTable("maps pgx levels to slog levels",
			func(severity tracelog.LogLevel, expected slog.Level) {
				Expect(pgxslog.ConvertSeverity(severity)).To(Equal(expected))
			},
			Entry("Error", tracelog.LogLevelError, slog.LevelError),
			Entry("Warn", tracelog.LogLevelWarn, slog.LevelWarn),
			Entry("Info", tracelog.LogLevelInfo, slog.LevelInfo),
			Entry("Debug", tracelog.LogLevelDebug, slog.LevelDebug),
			Entry("Trace", tracelog.LogLevelTrace, slog.LevelDebug-slog.Level(tracelog.LogLevelTrace)),
			Entry("None", tracelog.LogLevelNone, slog.LevelDebug-slog.Level(tracelog.LogLevelNone)),
		)
	})

	// -----------------------------------------------------------------------
	Describe("ConvertArgs()", func() {
		It("dereferences a *int pointer to its raw int value", func() {
			n := 42
			result := pgxslog.ConvertArgs([]any{&n})
			Expect(result).To(HaveLen(1))
			Expect(result[0]).To(Equal(42))
		})

		It("passes through a nil pointer unchanged", func() {
			var p *int
			result := pgxslog.ConvertArgs([]any{p})
			Expect(result).To(HaveLen(1))
			Expect(result[0]).To(Equal(p))
		})

		It("leaves non-pointer values unchanged", func() {
			result := pgxslog.ConvertArgs([]any{"hello", 42, true})
			Expect(result).To(ConsistOf("hello", 42, true))
		})

		It("dereferences multi-level pointers to the underlying value", func() {
			n := 42
			p := &n
			pp := &p
			result := pgxslog.ConvertArgs([]any{pp})
			Expect(result).To(HaveLen(1))
			Expect(result[0]).To(Equal(42))
		})

		It("handles a pointer to a nil pointer without panicking", func() {
			var p *int
			pp := &p
			result := pgxslog.ConvertArgs([]any{pp, nil})
			Expect(result).To(HaveLen(2))
			Expect(result[0]).To(Equal(p))
			Expect(result[1]).To(BeNil())
		})

		It("returns nil for an empty slice", func() {
			result := pgxslog.ConvertArgs([]any{})
			Expect(result).To(BeNil())
		})
	})

	// -----------------------------------------------------------------------
	Describe("ConvertAttr()", func() {
		DescribeTable("converts key to snake_case and preserves value",
			func(key, expectedKey string) {
				val := "test-value"
				attr := pgxslog.ConvertAttr(key, val)
				Expect(attr.Key).To(Equal(expectedKey))
				Expect(attr.Value.String()).To(Equal(val))
			},
			Entry("all lowercase", "sql", "sql"),
			Entry("pgx time maps to duration", "time", "duration"),
			Entry("pgx err maps to error", "err", "error"),
			Entry("camelCase", "rowsAffected", "rows_affected"),
			Entry("PascalCase", "Time", "time"),
			Entry("space separator", "row count", "row_count"),
			Entry("multi-word", "BatchSize", "batch_size"),
			Entry("all-caps acronym", "SQL", "sql"),
			Entry("acronym prefix", "SQLQuery", "sql_query"),
			Entry("acronym suffix", "querySQL", "query_sql"),
		)
	})

	// -----------------------------------------------------------------------
	Describe("ConvertError()", func() {
		DescribeTable("converts a PostgreSQL error to its SQLSTATE and the names it is about, without its text",
			func(pgErr *pgconn.PgError, attrs ...any) {
				pgErr.Message, pgErr.Detail, pgErr.Where = "SECRET", "SECRET", "SECRET"
				Expect(pgxslog.ConvertError(fmt.Errorf("query: %w", pgErr))).To(Equal(slog.Group("error", attrs...)))
			},
			Entry("no name", &pgconn.PgError{Code: "22P02"}, slog.String("code", "22P02")),
			Entry("a column", &pgconn.PgError{Code: "23502", TableName: "orders", ColumnName: "total"}, slog.String("code", "23502"), slog.String("table_name", "orders"), slog.String("column_name", "total")),
			Entry("a constraint", &pgconn.PgError{Code: "23514", TableName: "orders", ConstraintName: "orders_total_check"}, slog.String("code", "23514"), slog.String("table_name", "orders"), slog.String("constraint_name", "orders_total_check")),
		)

		It("converts any other error to its message", func() {
			Expect(pgxslog.ConvertError(errors.New("boom"))).To(Equal(slog.Group("error", slog.String("message", "boom"))))
		})

		It("converts no error to a zero attribute", func() {
			Expect(pgxslog.ConvertError(nil)).To(Equal(slog.Attr{}))
		})
	})

	// -----------------------------------------------------------------------
	Describe("Logger.Log()", func() {
		var (
			handler  *testHandler
			slogger  *slog.Logger
			logger   *pgxslog.Logger
			original *slog.Logger
		)

		BeforeEach(func() {
			original = slog.Default()
			handler = &testHandler{}
			slogger = slog.New(handler)
			slog.SetDefault(slogger)
			logger = pgxslog.New(pgxslog.WithLogger(slogger))
		})

		AfterEach(func() {
			slog.SetDefault(original)
		})

		Describe("level mapping", func() {
			DescribeTable("each severity emits the correct slog level",
				func(severity tracelog.LogLevel, expected slog.Level) {
					logger.Log(context.Background(), severity, "test", nil)
					Expect(handler.records).To(HaveLen(1))
					Expect(handler.records[0].Level).To(Equal(expected))
				},
				Entry("Error", tracelog.LogLevelError, slog.LevelError),
				Entry("Warn", tracelog.LogLevelWarn, slog.LevelWarn),
				Entry("Info", tracelog.LogLevelInfo, slog.LevelInfo),
				Entry("Debug", tracelog.LogLevelDebug, slog.LevelDebug),
			)
		})

		It("works safely with zero-value &Logger{}", func() {
			l := &pgxslog.Logger{}
			l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
				"sql": "SELECT 1",
			})
			Expect(handler.records).To(HaveLen(1))
			Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
		})

		It("ignores nil options passed to New", func() {
			l := pgxslog.New(nil, pgxslog.WithLogger(slogger), nil)
			l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
			Expect(handler.records).To(HaveLen(1))
		})

		It("sets record.Message to the passed message", func() {
			logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
			Expect(handler.records).To(HaveLen(1))
			Expect(handler.records[0].Message).To(Equal("Query"))
		})

		It("emits flat top-level attributes instead of wrapping in a query group", func() {
			logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
				"sql":        "SELECT 1",
				"time":       5 * time.Millisecond,
				"commandTag": "SELECT 1",
			})
			Expect(handler.records).To(HaveLen(1))
			Expect(findAttr(handler.records[0], "query")).To(BeNil())
			Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
			Expect(findAttr(handler.records[0], "time")).To(BeNil())
			durAttr := findAttr(handler.records[0], "duration")
			Expect(durAttr).NotTo(BeNil())
			Expect(durAttr.Value.Duration()).To(Equal(5 * time.Millisecond))
			Expect(findAttr(handler.records[0], "command_tag")).NotTo(BeNil())
		})

		Describe("WithSQL, WithQueryName, and WithNameRegexp", func() {
			It("includes sql and extracts name by default", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "-- name: FindUser\nSELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
				nameAttr := findAttr(handler.records[0], "name")
				Expect(nameAttr).NotTo(BeNil())
				Expect(nameAttr.Value.String()).To(Equal("FindUser"))
			})

			It("does not extract name when sql has no leading -- name: comment", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "SELECT 1\n-- name: MidQuery",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "name")).To(BeNil())
			})

			It("can extract query name without logging raw SQL", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithSQL(false),
				)
				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "-- name: FindUser\nSELECT secret FROM users",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "sql")).To(BeNil())
				nameAttr := findAttr(handler.records[0], "name")
				Expect(nameAttr).NotTo(BeNil())
				Expect(nameAttr.Value.String()).To(Equal("FindUser"))
			})

			It("omits extracted name when WithQueryName(false) is set", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithQueryName(false),
				)
				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "-- name: FindUser\nSELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "name")).To(BeNil())
			})

			It("does not duplicate name when Prepare already provides a non-empty name", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Prepare", map[string]any{
					"name": "stmt_1",
					"sql":  "-- name: FindUser\nSELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(countAttr(handler.records[0], "name")).To(Equal(1))
				Expect(findAttr(handler.records[0], "name").Value.String()).To(Equal("stmt_1"))
			})

			It("does not duplicate name on unnamed Prepare with empty name and SQL comment", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Prepare", map[string]any{
					"name": "",
					"sql":  "-- name: FindUser\nSELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(countAttr(handler.records[0], "name")).To(Equal(1))
				Expect(findAttr(handler.records[0], "name").Value.String()).To(Equal("FindUser"))
			})

			It("extracts name when SQL has leading whitespace and newlines", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "\n  -- name: FindUser\nSELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				nameAttr := findAttr(handler.records[0], "name")
				Expect(nameAttr).NotTo(BeNil())
				Expect(nameAttr.Value.String()).To(Equal("FindUser"))
			})

			It("supports a custom WithNameRegexp override with multiple capture groups and ignores nil", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithNameRegexp(regexp.MustCompile(`^/\*\s*op:(\w+)(?:\s+tag:(\w+))?\s*\*/`)),
					pgxslog.WithNameRegexp(nil),
				)

				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"sql": "/* op:ListOrders tag:v2 */ SELECT 1",
				})
				Expect(handler.records).To(HaveLen(1))
				nameAttr := findAttr(handler.records[0], "name")
				Expect(nameAttr).NotTo(BeNil())
				Expect(nameAttr.Value.String()).To(Equal("ListOrders"))
			})
		})

		Describe("WithArgs", func() {
			It("omits args by default even when logger has debug enabled", func() {
				logger.Log(context.Background(), tracelog.LogLevelDebug, "Query", map[string]any{
					"sql":  "SELECT 1 WHERE email = $1",
					"args": []any{"test@example.invalid"},
					"err":  errors.New("boom"),
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "error")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "args")).To(BeNil())
			})

			It("includes dereferenced args when WithArgs(true) is set", func() {
				n := 99
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithArgs(true),
				)

				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"args": []any{&n, "hello"},
				})
				Expect(handler.records).To(HaveLen(1))
				argsAttr := findAttr(handler.records[0], "args")
				Expect(argsAttr).NotTo(BeNil())
				Expect(argsAttr.Value.Any()).To(Equal([]any{99, "hello"}))
			})
		})

		Describe("WithErrorAttr", func() {
			var data map[string]any

			BeforeEach(func() {
				data = map[string]any{"sql": "SELECT $1", "err": errors.New("cannot encode SECRET")}
			})

			It("logs the attribute in place of the error", func() {
				logger := pgxslog.New(pgxslog.WithLogger(slogger), pgxslog.WithErrorAttr(func(err error) slog.Attr {
					return slog.String("error_type", fmt.Sprintf("%T", err))
				}))
				logger.Log(context.Background(), tracelog.LogLevelError, "Query", data)

				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "error")).To(BeNil())
				Expect(findAttr(handler.records[0], "error_type").Value.String()).To(Equal("*errors.errorString"))
				Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
			})

			It("omits the error when the attribute is zero", func() {
				logger := pgxslog.New(pgxslog.WithLogger(slogger), pgxslog.WithErrorAttr(func(error) slog.Attr { return slog.Attr{} }))
				logger.Log(context.Background(), tracelog.LogLevelError, "Query", data)

				Expect(handler.records).To(HaveLen(1))
				Expect(handler.records[0].NumAttrs()).To(Equal(1))
				Expect(findAttr(handler.records[0], "sql")).NotTo(BeNil())
			})

			It("logs a PostgreSQL error by its SQLSTATE by default", func() {
				data["err"] = &pgconn.PgError{Code: "22P02", Message: "invalid input: SECRET"}
				logger.Log(context.Background(), tracelog.LogLevelError, "Query", data)

				Expect(findAttr(handler.records[0], "error").Value.Group()).To(Equal([]slog.Attr{slog.String("code", "22P02")}))
			})

			It("restores the default when the function is nil", func() {
				logger := pgxslog.New(pgxslog.WithLogger(slogger), pgxslog.WithErrorAttr(nil))
				logger.Log(context.Background(), tracelog.LogLevelError, "Query", data)

				Expect(findAttr(handler.records[0], "error").Value.Group()).To(Equal([]slog.Attr{slog.String("message", "cannot encode SECRET")}))
			})
		})

		Describe("WithCommandTag", func() {
			It("includes command_tag, row_count, and already_prepared by default", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"commandTag":      "SELECT 1",
					"rowCount":        int64(3),
					"alreadyPrepared": true,
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "command_tag")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "row_count")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "already_prepared")).NotTo(BeNil())
			})

			It("omits command_tag, row_count, and already_prepared when disabled", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithCommandTag(false),
				)
				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"commandTag":      "SELECT 1",
					"rowCount":        int64(3),
					"alreadyPrepared": true,
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "command_tag")).To(BeNil())
				Expect(findAttr(handler.records[0], "row_count")).To(BeNil())
				Expect(findAttr(handler.records[0], "already_prepared")).To(BeNil())
			})
		})

		Describe("WithPID", func() {
			It("omits pid by default", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"pid": uint32(12345),
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "pid")).To(BeNil())
			})

			It("includes pid when WithPID(true) is set", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithPID(true),
				)

				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
					"pid": uint32(12345),
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "pid")).NotTo(BeNil())
			})
		})

		Describe("WithConnectionInfo", func() {
			It("omits host, port, database, table_name, and column_names by default", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Connect", map[string]any{
					"host":        "localhost",
					"port":        uint16(5432),
					"database":    "app",
					"tableName":   "users",
					"columnNames": []string{"id", "email"},
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "host")).To(BeNil())
				Expect(findAttr(handler.records[0], "port")).To(BeNil())
				Expect(findAttr(handler.records[0], "database")).To(BeNil())
				Expect(findAttr(handler.records[0], "table_name")).To(BeNil())
				Expect(findAttr(handler.records[0], "column_names")).To(BeNil())
			})

			It("includes connection and copy metadata when WithConnectionInfo(true) is set", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithConnectionInfo(true),
				)

				l.Log(context.Background(), tracelog.LogLevelInfo, "Connect", map[string]any{
					"host":        "localhost",
					"port":        uint16(5432),
					"database":    "app",
					"tableName":   "users",
					"columnNames": []string{"id", "email"},
				})
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "host")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "port")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "database")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "table_name")).NotTo(BeNil())
				Expect(findAttr(handler.records[0], "column_names")).NotTo(BeNil())
			})
		})

		Describe("WithCaller", func() {
			It("does not capture PC by default", func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
				Expect(handler.records).To(HaveLen(1))
				Expect(handler.records[0].PC).To(BeZero())
			})

			It("captures caller PC outside pgxslog when WithCaller(true) is set", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithCaller(true),
				)

				l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
				Expect(handler.records).To(HaveLen(1))
				Expect(handler.records[0].PC).NotTo(BeZero())
				fn := runtime.FuncForPC(handler.records[0].PC)
				Expect(fn).NotTo(BeNil())
				Expect(fn.Name()).To(ContainSubstring("pgxslog_test"))
			})
		})

		Describe("logger resolution", func() {
			It("falls back to slog.Default() when constructed without WithLogger", func() {
				l := pgxslog.New()
				l.Log(context.Background(), tracelog.LogLevelInfo, "default msg", nil)
				Expect(handler.records).To(HaveLen(1))
			})

			It("uses WithLoggerFromContext when configured and non-nil", func() {
				ctxHandler := &testHandler{}
				ctxLogger := slog.New(ctxHandler)

				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithLoggerFromContext(func(_ context.Context) *slog.Logger {
						return ctxLogger
					}),
				)
				l.Log(context.Background(), tracelog.LogLevelInfo, "ctx msg", nil)

				Expect(ctxHandler.records).To(HaveLen(1))
				Expect(handler.records).To(BeEmpty())
			})

			It("falls back to base logger when WithLoggerFromContext returns nil", func() {
				l := pgxslog.New(
					pgxslog.WithLogger(slogger),
					pgxslog.WithLoggerFromContext(func(_ context.Context) *slog.Logger {
						return nil
					}),
				)
				l.Log(context.Background(), tracelog.LogLevelInfo, "fallback msg", nil)

				Expect(handler.records).To(HaveLen(1))
			})
		})

		It("adds pgx_log_level for LogLevelTrace (level < Debug)", func() {
			logger.Log(context.Background(), tracelog.LogLevelTrace, "trace msg", nil)
			Expect(handler.records).To(HaveLen(1))
			Expect(findAttr(handler.records[0], "pgx_log_level")).NotTo(BeNil())
		})

		It("does not add pgx_log_level for Debug/Info/Warn/Error", func() {
			for _, severity := range []tracelog.LogLevel{
				tracelog.LogLevelDebug,
				tracelog.LogLevelInfo,
				tracelog.LogLevelWarn,
				tracelog.LogLevelError,
			} {
				handler.Reset()
				logger.Log(context.Background(), severity, "msg", nil)
				Expect(handler.records).To(HaveLen(1))
				Expect(findAttr(handler.records[0], "pgx_log_level")).To(BeNil())
			}
		})

		It("does not emit a record when handler is disabled for that level", func() {
			ddh := &disabledAtDebugHandler{}
			l := pgxslog.New(pgxslog.WithLogger(slog.New(ddh)))
			l.Log(context.Background(), tracelog.LogLevelDebug, "debug msg", nil)
			Expect(ddh.records).To(BeEmpty())
		})

		It("does not panic with a nil data map", func() {
			Expect(func() {
				logger.Log(context.Background(), tracelog.LogLevelInfo, "nil data", nil)
			}).NotTo(Panic())
			Expect(handler.records).To(HaveLen(1))
		})

		It("normalizes a nil context to context.Background()", func() {
			var (
				ctxInResolver context.Context
				ctxInFilter   context.Context
				nilCtx        context.Context
			)
			l := pgxslog.New(
				pgxslog.WithLogger(slogger),
				pgxslog.WithLoggerFromContext(func(ctx context.Context) *slog.Logger {
					ctxInResolver = ctx
					return nil
				}),
				pgxslog.WithFilter(func(ctx context.Context, _ pgxslog.Event) bool {
					ctxInFilter = ctx
					return true
				}),
			)

			Expect(func() {
				l.Log(nilCtx, tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT 1"})
			}).NotTo(Panic())
			Expect(ctxInResolver).NotTo(BeNil())
			Expect(ctxInFilter).NotTo(BeNil())
			Expect(handler.records).To(HaveLen(1))
		})

		It("is safe for concurrent Log calls", func() {
			l := pgxslog.New(
				pgxslog.WithLogger(slogger),
				pgxslog.WithArgs(true),
				pgxslog.WithCaller(true),
			)

			const goroutines = 16
			const iterations = 25
			var wg sync.WaitGroup
			wg.Add(goroutines)
			for i := range goroutines {
				go func(id int) {
					defer wg.Done()
					for range iterations {
						n := id
						l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
							"sql":        "-- name: ConcurrentQuery\nSELECT $1",
							"args":       []any{&n},
							"time":       time.Millisecond,
							"commandTag": "SELECT 1",
						})
					}
				}(i)
			}
			wg.Wait()

			Expect(handler.records).To(HaveLen(goroutines * iterations))
		})

		It("converts camelCase custom data map keys to snake_case", func() {
			logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
				"rowsAffected": 5,
			})
			Expect(handler.records).To(HaveLen(1))
			Expect(findAttr(handler.records[0], "rows_affected")).NotTo(BeNil())
		})

		It("emits attributes in deterministic sorted key order", func() {
			logger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
				"time":       5 * time.Millisecond,
				"sql":        "SELECT 1",
				"commandTag": "SELECT 1",
			})
			Expect(handler.records).To(HaveLen(1))
			var keys []string
			handler.records[0].Attrs(func(a slog.Attr) bool {
				keys = append(keys, a.Key)
				return true
			})
			Expect(keys).To(Equal([]string{"command_tag", "sql", "duration"}))
		})

		It("does not collide with slog top-level time key in flat JSON output", func() {
			var buf bytes.Buffer
			jsonLogger := slog.New(slog.NewJSONHandler(&buf, nil))
			l := pgxslog.New(pgxslog.WithLogger(jsonLogger))

			l.Log(context.Background(), tracelog.LogLevelError, "Query", map[string]any{
				"sql":  "SELECT 1",
				"time": 1500 * time.Microsecond,
				"err":  errors.New("boom"),
			})

			var payload map[string]any
			Expect(json.Unmarshal(buf.Bytes(), &payload)).To(Succeed())
			Expect(payload["time"]).To(BeAssignableToTypeOf(""))
			Expect(payload["duration"]).To(BeNumerically("==", int64(1500*time.Microsecond)))
			Expect(payload["error"]).To(Equal(map[string]any{"message": "boom"}))
		})

		It("nests attributes under a group when passed logger.WithGroup(\"db\")", func() {
			var buf bytes.Buffer
			jsonLogger := slog.New(slog.NewJSONHandler(&buf, nil)).WithGroup("db")
			l := pgxslog.New(pgxslog.WithLogger(jsonLogger))

			l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{
				"sql":        "-- name: Ping\nSELECT 1",
				"commandTag": "SELECT 1",
			})

			var payload map[string]any
			Expect(json.Unmarshal(buf.Bytes(), &payload)).To(Succeed())
			Expect(payload["msg"]).To(Equal("Query"))
			db, ok := payload["db"].(map[string]any)
			Expect(ok).To(BeTrue())
			Expect(db["name"]).To(Equal("Ping"))
			Expect(db["sql"]).To(Equal("-- name: Ping\nSELECT 1"))
			Expect(db["command_tag"]).To(Equal("SELECT 1"))
		})
	})
})
