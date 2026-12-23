package pgxslog_test

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/tracelog"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pgx-contrib/pgxslog"
)

var _ = Describe("Filters", func() {
	var (
		handler *testHandler
		slogger *slog.Logger
	)

	BeforeEach(func() {
		handler = &testHandler{}
		slogger = slog.New(handler)
	})

	It("supports Accept and Ignore custom filters", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.Accept(func(_ context.Context, e pgxslog.Event) bool {
				return e.Level <= tracelog.LogLevelInfo
			}),
			pgxslog.Ignore(func(_ context.Context, e pgxslog.Event) bool {
				return e.Message == "Prepare"
			}),
		)

		l.Log(context.Background(), tracelog.LogLevelDebug, "Query", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Prepare", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)

		Expect(handler.records).To(HaveLen(1))
		Expect(handler.records[0].Message).To(Equal("Query"))
	})

	It("supports AcceptEvent", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.AcceptEvent("Query", "BatchQuery"),
		)

		l.Log(context.Background(), tracelog.LogLevelInfo, "Connect", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "BatchQuery", nil)

		Expect(handler.records).To(HaveLen(2))
	})

	It("supports IgnoreEvent", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.IgnoreEvent("Acquire", "Release"),
		)

		l.Log(context.Background(), tracelog.LogLevelDebug, "Acquire", nil)
		l.Log(context.Background(), tracelog.LogLevelDebug, "Release", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)

		Expect(handler.records).To(HaveLen(1))
		Expect(handler.records[0].Message).To(Equal("Query"))
	})

	It("supports AcceptError and IgnoreError", func() {
		errLogger := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.AcceptError(),
		)
		errLogger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT 1"})
		errLogger.Log(context.Background(), tracelog.LogLevelError, "Query", map[string]any{"err": errors.New("boom")})
		Expect(handler.records).To(HaveLen(1))
		Expect(handler.records[0].Level).To(Equal(slog.LevelError))

		handler.Reset()
		okLogger := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.IgnoreError(),
		)
		okLogger.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT 1"})
		okLogger.Log(context.Background(), tracelog.LogLevelError, "Query", map[string]any{"err": errors.New("boom")})
		Expect(handler.records).To(HaveLen(1))
		Expect(handler.records[0].Level).To(Equal(slog.LevelInfo))
	})

	It("supports AcceptMinDuration for slow query logging", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.AcceptMinDuration(100*time.Millisecond),
		)

		l.Log(context.Background(), tracelog.LogLevelInfo, "Release", nil)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"time": 20 * time.Millisecond})
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"time": 100 * time.Millisecond})
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"time": 250 * time.Millisecond})

		Expect(handler.records).To(HaveLen(2))
	})

	It("supports IgnoreSQLContains without suppressing non-SQL events", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.IgnoreSQLContains("SELECT 1", "pg_stat"),
		)

		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT 1"})
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT * FROM pg_stat_activity"})
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT * FROM users"})
		l.Log(context.Background(), tracelog.LogLevelInfo, "Connect", map[string]any{"host": "localhost"})

		Expect(handler.records).To(HaveLen(2))
		Expect(handler.records[0].Message).To(Equal("Query"))
		Expect(handler.records[1].Message).To(Equal("Connect"))
	})

	It("ignores empty patterns in IgnoreSQLContains", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.IgnoreSQLContains(""),
		)

		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT * FROM users"})
		Expect(handler.records).To(HaveLen(1))

		handler.Reset()
		mixed := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.IgnoreSQLContains("", "pg_stat"),
		)
		mixed.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT * FROM users"})
		mixed.Log(context.Background(), tracelog.LogLevelInfo, "Query", map[string]any{"sql": "SELECT * FROM pg_stat_activity"})
		Expect(handler.records).To(HaveLen(1))
	})

	It("safely ignores nil filter functions", func() {
		l := pgxslog.New(
			pgxslog.WithLogger(slogger),
			pgxslog.WithFilter(nil),
			pgxslog.Ignore(nil),
			pgxslog.AcceptEvent("Query"),
		)
		l.Log(context.Background(), tracelog.LogLevelInfo, "Query", nil)
		Expect(handler.records).To(HaveLen(1))
	})
})
