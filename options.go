package pgxslog

import (
	"context"
	"log/slog"
	"regexp"
)

// defaultNameRegexp is the default regular expression used to extract the
// operation name from a SQL query comment.
var defaultNameRegexp = regexp.MustCompile(`^\s*--\s+name:\s+(\w+)`)

// Option configures a [Logger].
type Option func(*config)

type config struct {
	logger            *slog.Logger
	loggerFromContext func(ctx context.Context) *slog.Logger
	nameRegexp        *regexp.Regexp
	errorAttr         func(err error) slog.Attr

	withSQL            bool
	withArgs           bool
	withQueryName      bool
	withCommandTag     bool
	withPID            bool
	withConnectionInfo bool
	withCaller         bool

	filters []Filter
}

var defaultConfig = newConfig()

func newConfig(opts ...Option) *config {
	cfg := &config{
		nameRegexp:     defaultNameRegexp,
		withSQL:        true,
		withQueryName:  true,
		withCommandTag: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithLogger sets the base [*slog.Logger]. When nil or unset, [slog.Default] is
// used dynamically on each call.
func WithLogger(logger *slog.Logger) Option {
	return func(c *config) {
		c.logger = logger
	}
}

// WithLoggerFromContext sets an optional hook to resolve a per-call [*slog.Logger]
// from ctx. If unset or if fn returns nil, the logger set via [WithLogger] (or
// [slog.Default]) is used.
func WithLoggerFromContext(fn func(ctx context.Context) *slog.Logger) Option {
	return func(c *config) {
		c.loggerFromContext = fn
	}
}

// WithNameRegexp overrides the regular expression used when [WithQueryName] is
// enabled. By default, leading "-- name: <Name>" SQL comments are matched.
// Passing nil is ignored.
func WithNameRegexp(re *regexp.Regexp) Option {
	return func(c *config) {
		if re != nil {
			c.nameRegexp = re
		}
	}
}

// WithErrorAttr sets the function that converts the error of an event to the
// attribute it is logged as. By default an error is logged as it is, under
// "error". The text of an error may quote the arguments of its query, even when
// [WithArgs] is disabled: use fn to log less of it. When fn returns a zero
// [slog.Attr], the error is not logged. Passing nil restores the default.
func WithErrorAttr(fn func(err error) slog.Attr) Option {
	return func(c *config) {
		c.errorAttr = fn
	}
}

// WithSQL enables or disables logging the "sql" attribute (enabled by default).
func WithSQL(enabled bool) Option {
	return func(c *config) {
		c.withSQL = enabled
	}
}

// WithArgs enables or disables logging bound query arguments under "args" with
// pointer values dereferenced (disabled by default).
func WithArgs(enabled bool) Option {
	return func(c *config) {
		c.withArgs = enabled
	}
}

// WithQueryName enables or disables extracting the "name" attribute from SQL
// comments matching the configured name regexp (enabled by default).
func WithQueryName(enabled bool) Option {
	return func(c *config) {
		c.withQueryName = enabled
	}
}

// WithCommandTag enables or disables logging execution result metadata
// ("command_tag", "row_count", "already_prepared") (enabled by default).
func WithCommandTag(enabled bool) Option {
	return func(c *config) {
		c.withCommandTag = enabled
	}
}

// WithPID enables or disables logging the PostgreSQL backend process ID under
// "pid" (disabled by default).
func WithPID(enabled bool) Option {
	return func(c *config) {
		c.withPID = enabled
	}
}

// WithConnectionInfo enables or disables logging connection and copy metadata
// ("host", "port", "database", "table_name", "column_names") (disabled by default).
func WithConnectionInfo(enabled bool) Option {
	return func(c *config) {
		c.withConnectionInfo = enabled
	}
}

// WithCaller enables or disables capturing the caller PC via [runtime.Callers]
// for handlers with AddSource enabled (disabled by default).
func WithCaller(enabled bool) Option {
	return func(c *config) {
		c.withCaller = enabled
	}
}
