package pgxslog_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/tracelog"
	"github.com/pgx-contrib/pgxslog"
)

func ExampleNew() {
	url := os.Getenv("PGX_DATABASE_URL")
	if url == "" {
		return
	}

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		panic(err)
	}

	config.ConnConfig.Tracer = &tracelog.TraceLog{
		Logger: pgxslog.New(
			pgxslog.WithLogger(slog.Default().WithGroup("db")),
		),
		LogLevel: tracelog.LogLevelTrace,
	}

	conn, err := pgxpool.NewWithConfig(context.TODO(), config)
	if err != nil {
		panic(err)
	}
	defer conn.Close()

	rows, err := conn.Query(context.TODO(), "SELECT * from customer")
	if err != nil {
		panic(err)
	}
	defer rows.Close()

	type Customer struct {
		FirstName string `db:"first_name"`
		LastName  string `db:"last_name"`
	}

	for rows.Next() {
		customer, err := pgx.RowToStructByName[Customer](rows)
		if err != nil {
			panic(err)
		}

		fmt.Println(customer.FirstName)
	}
}
