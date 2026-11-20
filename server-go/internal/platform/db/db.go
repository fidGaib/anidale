// Package db — пул соединений с PostgreSQL и миграции схемы.
package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open создаёт пул и проверяет, что база отвечает.
func Open(ctx context.Context, url string, poolSize int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("адрес базы: %w", err)
	}
	if poolSize > 0 {
		cfg.MaxConns = poolSize
	}
	cfg.MaxConnIdleTime = 5 * time.Minute
	// Даты в схеме — timestamp без пояса, Prisma писала их в UTC. Сессия в UTC, чтобы
	// и значения по умолчанию (CURRENT_TIMESTAMP), и сравнения с now() были в том же поясе.
	// Время из Go передаём тоже в UTC: pgx пишет в timestamp время «как на часах», без пересчёта.
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("база не отвечает: %w", err)
	}
	return pool, nil
}

// IsNoRows — запрос не нашёл строку.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// IsUniqueViolation — нарушено ограничение уникальности (например, занятая почта).
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// Querier — общее у пула и транзакции: сервисы пишут запросы, не зная, в транзакции ли они.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// InTx выполняет fn в транзакции: ошибка или паника откатывают её.
func InTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, fn)
}
