package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PgListener struct {
	pool    *pgxpool.Pool
	conn    *pgxpool.Conn
	channel string
}

func NewListener(ctx context.Context, pool *pgxpool.Pool, channel string) (*PgListener, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire: %w", err)
	}

	query := "LISTEN " + pgx.Identifier{channel}.Sanitize()
	if _, err := conn.Exec(ctx, query); err != nil {
		conn.Release()
		return nil, fmt.Errorf("LISTEN: %w", err)
	}

	return &PgListener{
		pool:    pool,
		conn:    conn,
		channel: channel,
	}, nil
}

func (l *PgListener) Wait(ctx context.Context) (string, error) {
	notification, err := l.conn.Conn().WaitForNotification(ctx)
	if err != nil {
		return "", err
	}
	return notification.Payload, nil
}

func (l *PgListener) Close() {
	if l.conn != nil {
		l.conn.Release()
	}
}
