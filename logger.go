// Package pgxslog provides a [tracelog.Logger] implementation that routes pgx v5
// query and connection events to Go's standard [log/slog] logger.
package pgxslog

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/tracelog"
)

var _ tracelog.Logger = (*Logger)(nil)

// Logger is a [tracelog.Logger] that routes pgx events to a [*slog.Logger].
type Logger struct {
	config *config
}

// New returns a [Logger] configured with the given options.
// With no options, it logs to [slog.Default] with SQL, extracted query names,
// and command tags enabled, and sensitive/noisy fields disabled.
func New(opts ...Option) *Logger {
	return &Logger{
		config: newConfig(opts...),
	}
}

func (x *Logger) cfg() *config {
	if x.config != nil {
		return x.config
	}
	return defaultConfig
}

// Log implements [tracelog.Logger].
func (x *Logger) Log(ctx context.Context, severity tracelog.LogLevel, message string, data map[string]any) {
	if ctx == nil {
		ctx = context.Background()
	}

	cfg := x.cfg()
	level := ConvertSeverity(severity)

	logger := x.resolveLogger(ctx, cfg)
	if !logger.Enabled(ctx, level) {
		return
	}

	if len(cfg.filters) > 0 {
		event := Event{
			Level:   severity,
			Message: message,
			Data:    data,
		}
		for _, filter := range cfg.filters {
			if !filter(ctx, event) {
				return
			}
		}
	}

	var pc uintptr
	if cfg.withCaller {
		pc = callerPC()
	}

	attrs := make([]slog.Attr, 0, len(data)+2)
	if level < slog.LevelDebug {
		attrs = append(attrs, slog.Any("pgx_log_level", severity))
	}

	if len(data) > 0 {
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		hasExplicitName := hasNonEmptyString(data, "name")
		var extractedName string
		if cfg.withQueryName && !hasExplicitName {
			if value, ok := data["sql"].(string); ok {
				if match := cfg.nameRegexp.FindStringSubmatch(value); len(match) >= 2 && match[1] != "" {
					extractedName = match[1]
				}
			}
		}

		for _, k := range keys {
			v := data[k]
			switch k {
			case "name":
				if extractedName != "" {
					if s, ok := v.(string); ok && s == "" {
						continue
					}
				}
			case "sql":
				if extractedName != "" {
					attrs = append(attrs, slog.String("name", extractedName))
				}
				if !cfg.withSQL {
					continue
				}
			case "args":
				if !cfg.withArgs {
					continue
				}
				if args, ok := v.([]any); ok {
					v = ConvertArgs(args)
				}
			case "commandTag", "rowCount", "alreadyPrepared":
				if !cfg.withCommandTag {
					continue
				}
			case "err":
				if err, ok := v.(error); ok && cfg.errorAttr != nil {
					if attr := cfg.errorAttr(err); !attr.Equal(slog.Attr{}) {
						attrs = append(attrs, attr)
					}
					continue
				}
			case "pid":
				if !cfg.withPID {
					continue
				}
			case "host", "port", "database", "tableName", "columnNames":
				if !cfg.withConnectionInfo {
					continue
				}
			}

			attrs = append(attrs, ConvertAttr(k, v))
		}
	}

	record := slog.NewRecord(time.Now(), level, message, pc)
	record.AddAttrs(attrs...)
	_ = logger.Handler().Handle(ctx, record)
}

func (x *Logger) resolveLogger(ctx context.Context, cfg *config) *slog.Logger {
	if cfg.loggerFromContext != nil {
		if logger := cfg.loggerFromContext(ctx); logger != nil {
			return logger
		}
	}
	if cfg.logger != nil {
		return cfg.logger
	}
	return slog.Default()
}

// callerPC walks the call stack and returns the first PC outside pgxslog and pgx.
func callerPC() uintptr {
	var pcs [16]uintptr
	n := runtime.Callers(3, pcs[:])
	if n == 0 {
		return 0
	}

	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if !isInternalFrame(frame.Function) {
			return frame.PC
		}
		if !more {
			break
		}
	}

	return 0
}

func isInternalFrame(fn string) bool {
	return strings.HasPrefix(fn, "github.com/pgx-contrib/pgxslog.") ||
		strings.HasPrefix(fn, "github.com/jackc/pgx/v5.") ||
		strings.HasPrefix(fn, "github.com/jackc/pgx/v5/") ||
		strings.HasPrefix(fn, "github.com/jackc/puddle/v2.") ||
		strings.HasPrefix(fn, "github.com/jackc/puddle/v2/")
}

func hasNonEmptyString(data map[string]any, key string) bool {
	s, ok := data[key].(string)
	return ok && s != ""
}

// ConvertSeverity converts the severity to a [slog.Level].
func ConvertSeverity(severity tracelog.LogLevel) slog.Level {
	level := slog.LevelDebug - slog.Level(severity)

	switch severity {
	case tracelog.LogLevelDebug:
		level = slog.LevelDebug
	case tracelog.LogLevelInfo:
		level = slog.LevelInfo
	case tracelog.LogLevelWarn:
		level = slog.LevelWarn
	case tracelog.LogLevelError:
		level = slog.LevelError
	}

	return level
}

// ConvertArgs converts the arguments to a collection of interfaces,
// dereferencing pointer values.
func ConvertArgs(args []any) []any {
	if len(args) == 0 {
		return nil
	}

	vc := make([]any, 0, len(args))
	for _, value := range args {
		vref := reflect.ValueOf(value)
		for vref.Kind() == reflect.Pointer {
			if vref.IsNil() {
				break
			}
			vref = vref.Elem()
		}
		switch {
		case !vref.IsValid() || !vref.CanInterface():
			vc = append(vc, value)
		default:
			vc = append(vc, vref.Interface())
		}
	}

	return vc
}

// ConvertError converts an error to an "error" group. The message of a
// [pgconn.PgError] may quote a value of the query, so its group has the SQLSTATE,
// as "code", and the "table_name", the "column_name" and the "constraint_name" it
// is about, if any. The group of any other error has its "message". A nil error is
// converted to a zero [slog.Attr].
func ConvertError(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return slog.Group("error", slog.String("message", err.Error()))
	}

	attrs := []any{slog.String("code", pgErr.Code)}
	if pgErr.TableName != "" {
		attrs = append(attrs, slog.String("table_name", pgErr.TableName))
	}
	if pgErr.ColumnName != "" {
		attrs = append(attrs, slog.String("column_name", pgErr.ColumnName))
	}
	if pgErr.ConstraintName != "" {
		attrs = append(attrs, slog.String("constraint_name", pgErr.ConstraintName))
	}

	return slog.Group("error", attrs...)
}

// ConvertAttr converts the key and value to a snake_case [slog.Attr].
// pgx's "time" key is mapped to "duration" to avoid colliding with slog's
// top-level "time" timestamp key, and "err" is mapped to "error",
// as [ConvertError] converts it.
func ConvertAttr(key string, value any) slog.Attr {
	switch key {
	case "time":
		if d, ok := value.(time.Duration); ok {
			return slog.Duration("duration", d)
		}
		return slog.Any("duration", value)
	case "err":
		if err, ok := value.(error); ok {
			return ConvertError(err)
		}
		return slog.Any("error", value)
	case "sql", "args", "name", "pid", "host", "port", "database":
		return slog.Any(key, value)
	case "commandTag":
		return slog.Any("command_tag", value)
	case "rowCount":
		return slog.Any("row_count", value)
	case "alreadyPrepared":
		return slog.Any("already_prepared", value)
	case "tableName":
		return slog.Any("table_name", value)
	case "columnNames":
		return slog.Any("column_names", value)
	}

	runes := []rune(key)
	builder := &strings.Builder{}

	for i, ch := range runes {
		if unicode.IsSpace(ch) {
			if builder.Len() > 0 {
				builder.WriteRune('_')
			}
			continue
		}

		if unicode.IsUpper(ch) && builder.Len() > 0 {
			prev := runes[i-1]
			var next rune
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			// insert underscore when transitioning from lower→upper,
			// or at the end of an uppercase run before a lowercase letter
			// (e.g. "SQLQuery" → "sql_query", not "s_q_l_query")
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && unicode.IsLower(next)) {
				builder.WriteRune('_')
			}
		}

		builder.WriteRune(unicode.ToLower(ch))
	}

	return slog.Any(builder.String(), value)
}
