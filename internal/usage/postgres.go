package usage

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schemaSQL string

const insetUsageEventSQL = `
		INSERT INTO usage_events
		    (created_at, request_id, client, model, provider, prompt_tokens, completion_tokens, cost_usd, cached)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
`

const getSummarySQL = `
	SELECT model,
       provider,
       COUNT(*)                             AS requests,
       COUNT(*) FILTER (WHERE cached)       AS cached_requests,
       COALESCE(SUM(prompt_tokens), 0)      AS prompt_tokens,
       COALESCE(SUM(completion_tokens), 0)  AS completion_tokens,
       COALESCE(SUM(cost_usd), 0)           AS cost_usd
	FROM usage_events
	WHERE client = $1 AND created_at >= $2 AND created_at < $3
	GROUP BY model, provider
	ORDER BY model, provider
`

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(ctx context.Context, connString string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, err
	}

	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}

	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return &Postgres{
		pool: pool,
	}, nil
}

func (db *Postgres) Record(ctx context.Context, e Event) error {
	createdAt := e.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	_, err := db.pool.Exec(ctx, insetUsageEventSQL,
		createdAt, e.RequestID, e.Client, e.Model, e.Provider,
		e.PromptTokens, e.CompletionTokens, e.CostUSD, e.Cached,
	)
	if err != nil {
		return fmt.Errorf("insert usage event: %w", err)
	}
	return nil
}

func (db *Postgres) Summary(ctx context.Context, client string, from, to time.Time) ([]ModelUsage, error) {
	rows, err := db.pool.Query(ctx, getSummarySQL, client, from, to)
	if err != nil {
		return nil, fmt.Errorf("query usage summary: %w", err)
	}
	usage, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ModelUsage, error) {
		var u ModelUsage
		err := row.Scan(&u.Model, &u.Provider, &u.Requests, &u.CachedRequests, &u.PromptTokens, &u.CompletionTokens, &u.CostUSD)
		return u, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan usage summary: %w", err)
	}
	return usage, nil
}

func (db *Postgres) Close() {
	db.pool.Close()
}
