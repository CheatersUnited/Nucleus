package database

import (
	"context"
	"embed"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Open(context context.Context, address string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(context, address)
	if err != nil {
		return nil, err
	}

	if err := migrate(context, pool); err != nil {
		pool.Close()
		return nil, err
	}

	return pool, nil
}

func migrate(context context.Context, pool *pgxpool.Pool) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}

	connection := stdlib.OpenDBFromPool(pool)
	defer connection.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, connection, files)
	if err != nil {
		return err
	}

	_, err = provider.Up(context)
	return err
}
