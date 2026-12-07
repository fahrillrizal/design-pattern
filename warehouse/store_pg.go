package warehouse

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ConnectPG opens a pool from DATABASE_URL and verifies connectivity.
func ConnectPG(ctx context.Context) (*pgxpool.Pool, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL environment variable is required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// lockBatches loads live batches of a SKU for update.
func lockBatches(ctx context.Context, tx pgx.Tx, sku string) ([]ItemBatch, error) {
	return queryBatches(ctx, tx, `
		SELECT batch_id, sku, quantity, created_at, expired_at
		FROM item_batches
		WHERE sku = $1 AND quantity > 0
		ORDER BY created_at ASC
		FOR UPDATE`, sku)
}

// expiringBatches loads batches expiring before deadline.
func expiringBatches(ctx context.Context, q querier, deadline time.Time) ([]ItemBatch, error) {
	return queryBatches(ctx, q, `
		SELECT batch_id, sku, quantity, created_at, expired_at
		FROM item_batches
		WHERE quantity > 0 AND expired_at IS NOT NULL AND expired_at <= $1
		ORDER BY expired_at ASC`, deadline)
}

func (w *Warehouse) expiringBatches(ctx context.Context, deadline time.Time) ([]ItemBatch, error) {
	return expiringBatches(ctx, w.pool, deadline)
}

func queryBatches(ctx context.Context, q querier, sql string, args ...any) ([]ItemBatch, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var batches []ItemBatch
	for rows.Next() {
		var b ItemBatch
		var expired *time.Time
		if err := rows.Scan(&b.BatchID, &b.SKU, &b.Quantity, &b.CreatedAt, &expired); err != nil {
			return nil, err
		}
		if expired != nil {
			b.ExpiredAt = *expired
		}
		batches = append(batches, b)
	}
	return batches, rows.Err()
}
