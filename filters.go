package pgxslog

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/tracelog"
)

// Event represents a pgx tracelog event passed to Filter functions.
type Event struct {
	Level   tracelog.LogLevel
	Message string
	Data    map[string]any
}

// Filter determines whether an event should be logged.
// Returning false suppresses the log record.
type Filter func(ctx context.Context, event Event) bool

// Accept returns a Filter that logs events matching fn.
func Accept(fn Filter) Filter {
	return fn
}

// Ignore returns a Filter that suppresses events matching fn.
func Ignore(fn Filter) Filter {
	return func(ctx context.Context, event Event) bool {
		return !fn(ctx, event)
	}
}

// AcceptEvent logs only events whose message matches one of messages.
func AcceptEvent(messages ...string) Filter {
	return func(_ context.Context, event Event) bool {
		return slices.Contains(messages, event.Message)
	}
}

// IgnoreEvent suppresses events whose message matches one of messages.
func IgnoreEvent(messages ...string) Filter {
	return func(_ context.Context, event Event) bool {
		return !slices.Contains(messages, event.Message)
	}
}

// AcceptError logs only events that contain a non-nil "err" entry.
func AcceptError() Filter {
	return func(_ context.Context, event Event) bool {
		return event.Data["err"] != nil
	}
}

// IgnoreError suppresses events that contain a non-nil "err" entry.
func IgnoreError() Filter {
	return func(_ context.Context, event Event) bool {
		return event.Data["err"] == nil
	}
}

// AcceptMinDuration logs only events whose "time" duration is at least min.
func AcceptMinDuration(min time.Duration) Filter {
	return func(_ context.Context, event Event) bool {
		d, ok := event.Data["time"].(time.Duration)
		return ok && d >= min
	}
}

// IgnoreSQLContains suppresses events whose "sql" contains any of substrs.
// Events without a string "sql" field are not suppressed.
func IgnoreSQLContains(substrs ...string) Filter {
	return func(_ context.Context, event Event) bool {
		sql, ok := event.Data["sql"].(string)
		if !ok {
			return true
		}
		for _, substr := range substrs {
			if strings.Contains(sql, substr) {
				return false
			}
		}
		return true
	}
}
