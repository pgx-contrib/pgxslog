package pgxslog

import (
	"context"
	"log/slog"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/tracelog"
)

// NameRegexp is a regular expression to extract the operation name from a SQL query.
var NameRegexp = regexp.MustCompile(`^--\s+name:\s+(\w+)`)

var _ tracelog.Logger = (*Logger)(nil)

// Config configures what pgxslog logs and how events are filtered.
type Config struct {
	// LoggerFromContext optionally resolves a per-call *slog.Logger from ctx.
	// If nil or if it returns nil, the logger passed to New/NewWithConfig
	// (or slog.Default()) is used.
	LoggerFromContext func(ctx context.Context) *slog.Logger

	// WithSQL includes the "sql" attribute.
	WithSQL bool
	// WithArgs includes bound query arguments ("args"), with pointers dereferenced.
	WithArgs bool
	// WithQueryName extracts the "name" attribute from "-- name: <Name>" SQL comments.
	WithQueryName bool
	// WithCommandTag includes execution result metadata ("command_tag", "row_count", "already_prepared").
	WithCommandTag bool
	// WithPID includes the PostgreSQL backend process ID ("pid").
	WithPID bool
	// WithConnectionInfo includes connection and copy metadata ("host", "port", "database", "table_name", "column_names").
	WithConnectionInfo bool
	// WithCaller captures the caller PC via runtime.Callers for handlers with AddSource enabled.
	WithCaller bool

	// Filters control whether an event is logged. Every filter must return true
	// for the event to be emitted.
	Filters []Filter
}

// DefaultConfig returns a Config with safe defaults: SQL, extracted query names,
// and command tags are logged, while potentially sensitive or noisy fields such
// as bound arguments, backend PIDs, connection info, and caller stacks are off.
func DefaultConfig() Config {
	return Config{
		WithSQL:        true,
		WithQueryName:  true,
		WithCommandTag: true,
	}
}

// Logger is a tracelog.Logger that routes pgx events to a slog.Logger.
type Logger struct {
	logger *slog.Logger
	config Config
}

// New returns a Logger configured with DefaultConfig.
// If logger is nil, slog.Default() is used.
func New(logger *slog.Logger) *Logger {
	return NewWithConfig(logger, DefaultConfig())
}

// NewWithConfig returns a Logger configured with the given Config.
// If logger is nil, slog.Default() is used.
func NewWithConfig(logger *slog.Logger, config Config) *Logger {
	return &Logger{
		logger: logger,
		config: config,
	}
}

// NewWithFilters returns a Logger configured with DefaultConfig and the given Filters.
// If logger is nil, slog.Default() is used.
func NewWithFilters(logger *slog.Logger, filters ...Filter) *Logger {
	cfg := DefaultConfig()
	cfg.Filters = filters
	return NewWithConfig(logger, cfg)
}

// Log implements tracelog.Logger.
func (x *Logger) Log(ctx context.Context, severity tracelog.LogLevel, message string, data map[string]any) {
	level := ConvertSeverity(severity)

	logger := x.resolveLogger(ctx)
	if !logger.Enabled(ctx, level) {
		return
	}

	if len(x.config.Filters) > 0 {
		event := Event{
			Level:   severity,
			Message: message,
			Data:    data,
		}
		for _, filter := range x.config.Filters {
			if filter != nil && !filter(ctx, event) {
				return
			}
		}
	}

	var pc uintptr
	if x.config.WithCaller {
		var pcs [1]uintptr
		switch message {
		case "Query":
			runtime.Callers(7, pcs[:])
		case "BatchQuery", "BatchClose":
			runtime.Callers(6, pcs[:])
		default:
			runtime.Callers(4, pcs[:])
		}
		pc = pcs[0]
	}

	var attrs []slog.Attr
	if level < slog.LevelDebug {
		attrs = append(attrs, slog.Any("PGX_LOG_LEVEL", severity))
	}

	hasExplicitName := hasNonEmptyString(data, "name")

	for k, v := range data {
		switch k {
		case "sql":
			if x.config.WithQueryName && !hasExplicitName {
				if value, ok := v.(string); ok {
					if match := NameRegexp.FindStringSubmatch(value); len(match) == 2 {
						attrs = append(attrs, slog.String("name", match[1]))
					}
				}
			}
			if !x.config.WithSQL {
				continue
			}
		case "args":
			if !x.config.WithArgs {
				continue
			}
			if args, ok := v.([]any); ok {
				v = ConvertArgs(args)
			}
		case "commandTag", "rowCount", "alreadyPrepared":
			if !x.config.WithCommandTag {
				continue
			}
		case "pid":
			if !x.config.WithPID {
				continue
			}
		case "host", "port", "database", "tableName", "columnNames":
			if !x.config.WithConnectionInfo {
				continue
			}
		}

		attrs = append(attrs, ConvertAttr(k, v))
	}

	record := slog.NewRecord(time.Now(), level, message, pc)
	record.AddAttrs(attrs...)
	_ = logger.Handler().Handle(ctx, record)
}

func (x *Logger) resolveLogger(ctx context.Context) *slog.Logger {
	if x.config.LoggerFromContext != nil {
		if logger := x.config.LoggerFromContext(ctx); logger != nil {
			return logger
		}
	}
	if x.logger != nil {
		return x.logger
	}
	return slog.Default()
}

func hasNonEmptyString(data map[string]any, key string) bool {
	if data == nil {
		return false
	}
	s, ok := data[key].(string)
	return ok && s != ""
}

// ConvertSeverity converts the severity to a slog.Level.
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

// ConvertArgs converts the arguments to a collection of interfaces.
func ConvertArgs(args []any) []any {
	var vc []any

	for _, value := range args {
		vref := reflect.ValueOf(value)
		vref = reflect.Indirect(vref)
		switch {
		case !vref.IsValid():
			vc = append(vc, value)
		case !vref.CanInterface():
			vc = append(vc, value)
		default:
			vc = append(vc, vref.Interface())
		}
	}

	return vc
}

// ConvertAttr converts the key and value to an attribute.
func ConvertAttr(key string, value any) slog.Attr {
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
