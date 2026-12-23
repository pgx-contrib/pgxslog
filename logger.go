package pgxslog

import (
	"context"
	"log/slog"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/tracelog"
)

// defaultNameRegexp is the default regular expression used to extract the
// operation name from a SQL query comment.
var defaultNameRegexp = regexp.MustCompile(`^--\s+name:\s+(\w+)`)

var _ tracelog.Logger = (*Logger)(nil)

// Config configures what pgxslog logs and how events are filtered.
type Config struct {
	// LoggerFromContext optionally resolves a per-call *slog.Logger from ctx.
	// If nil or if it returns nil, the logger passed to New/NewWithConfig
	// (or slog.Default()) is used.
	LoggerFromContext func(ctx context.Context) *slog.Logger

	// NameRegexp optionally overrides the regular expression used when
	// WithQueryName is enabled. DefaultConfig sets this to match leading
	// "-- name: <Name>" SQL comments; if left nil, the same default is used.
	NameRegexp *regexp.Regexp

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
		NameRegexp:     defaultNameRegexp,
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
	config.Filters = slices.Clone(config.Filters)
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
		nameRegexp := x.config.NameRegexp
		if nameRegexp == nil {
			nameRegexp = defaultNameRegexp
		}

		for _, k := range keys {
			v := data[k]
			switch k {
			case "sql":
				if x.config.WithQueryName && !hasExplicitName {
					if value, ok := v.(string); ok {
						if match := nameRegexp.FindStringSubmatch(value); len(match) == 2 {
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

	return pcs[0]
}

func isInternalFrame(fn string) bool {
	return strings.HasPrefix(fn, "github.com/pgx-contrib/pgxslog.") ||
		strings.HasPrefix(fn, "github.com/jackc/pgx/v5.") ||
		strings.HasPrefix(fn, "github.com/jackc/pgx/v5/")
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

// ConvertAttr converts the key and value to a snake_case slog.Attr.
// pgx's "time" key is mapped to "duration" to avoid colliding with slog's
// top-level "time" timestamp key, and "err" is mapped to "error".
func ConvertAttr(key string, value any) slog.Attr {
	switch key {
	case "time":
		if d, ok := value.(time.Duration); ok {
			return slog.Duration("duration", d)
		}
		return slog.Any("duration", value)
	case "err":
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
