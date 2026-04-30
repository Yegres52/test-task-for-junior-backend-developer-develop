package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TryWithAdvisoryLock(ctx context.Context, pool *pgxpool.Pool, key int64, fn func(context.Context) error) (bool, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil {
		return false, err
	}

	if !locked {
		return false, nil
	}

	fnErr := fn(ctx)
	_, unlockErr := conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)

	if fnErr != nil {
		return true, errors.Join(fnErr, unlockErr)
	}
	if unlockErr != nil {
		return true, unlockErr
	}

	return true, nil
}
