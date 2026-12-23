package pgxslog

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/tracelog"
)

// Event represents a pgx tracelog event passed to [Filter] functions.
//
// In pgx/v5/tracelog, Message is one of: "Query", "Prepare", "BatchQuery",
// "BatchClose", "CopyFrom", "Connect", "Acquire", or "Release".
type Event struct {
	Level   tracelog.LogLevel
	Message string
	Data    map[string]any
}

// Filter determines whether an event should be logged.
// Returning false suppresses the log record.
type Filter func(ctx context.Context, event Event) bool

// WithFilter registers a [Filter] predicate. Every registered filter must
// return true for an event to be emitted. Passing nil is ignored.
func WithFilter(fn Filter) Option {
	return func(c *config) {
		if fn != nil {
			c.filters = append(c.filters, fn)
		}
	}
}

// Accept registers a [Filter] that logs only events matching fn.
func Accept(fn Filter) Option {
	return WithFilter(fn)
}

// Ignore registers a [Filter] that suppresses events matching fn.
func Ignore(fn Filter) Option {
	if fn == nil {
		return nil
	}
	return WithFilter(func(ctx context.Context, event Event) bool {
		return !fn(ctx, event)
	})
}

// AcceptEvent logs only events whose message matches one of messages.
func AcceptEvent(messages ...string) Option {
	allowed := slices.Clone(messages)
	return WithFilter(func(_ context.Context, event Event) bool {
		return slices.Contains(allowed, event.Message)
	})
}

// IgnoreEvent suppresses events whose message matches one of messages.
func IgnoreEvent(messages ...string) Option {
	ignored := slices.Clone(messages)
	return WithFilter(func(_ context.Context, event Event) bool {
		return !slices.Contains(ignored, event.Message)
	})
}

// AcceptError logs only events that contain a non-nil "err" entry.
func AcceptError() Option {
	return WithFilter(func(_ context.Context, event Event) bool {
		return event.Data["err"] != nil
	})
}

// IgnoreError suppresses events that contain a non-nil "err" entry.
func IgnoreError() Option {
	return WithFilter(func(_ context.Context, event Event) bool {
		return event.Data["err"] == nil
	})
}

// AcceptMinDuration logs only events whose "time" duration is at least min.
func AcceptMinDuration(min time.Duration) Option {
	return WithFilter(func(_ context.Context, event Event) bool {
		d, ok := event.Data["time"].(time.Duration)
		return ok && d >= min
	})
}

// IgnoreSQLContains suppresses events whose "sql" contains any non-empty string
// in substrs. Empty strings are ignored. Events without a string "sql" field
// are not suppressed.
func IgnoreSQLContains(substrs ...string) Option {
	patterns := make([]string, 0, len(substrs))
	for _, s := range substrs {
		if s != "" {
			patterns = append(patterns, s)
		}
	}
	if len(patterns) == 0 {
		return nil
	}
	return WithFilter(func(_ context.Context, event Event) bool {
		sql, ok := event.Data["sql"].(string)
		if !ok {
			return true
		}
		for _, substr := range patterns {
			if strings.Contains(sql, substr) {
				return false
			}
		}
		return true
	})
}
