package usage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestPostgres(t *testing.T) *Postgres {
	t.Helper()
	url := os.Getenv("LLMGW_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("LLMGW_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	db, err := NewPostgres(ctx, url)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	_, err = db.pool.Exec(ctx, "TRUNCATE usage_events")
	require.NoError(t, err)
	return db
}

func TestPostgres_SchemaIsIdempotent(t *testing.T) {
	newTestPostgres(t)

	again, err := NewPostgres(context.Background(), os.Getenv("LLMGW_TEST_POSTGRES_URL"))
	require.NoError(t, err)
	again.Close()
}

func TestPostgres_RecordAndSummary(t *testing.T) {
	db := newTestPostgres(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	events := []Event{
		{RequestID: "1", Client: "alice", Model: "llama", Provider: "groq", PromptTokens: 100, CompletionTokens: 50, CostUSD: 0.0001, CreatedAt: t0},
		{RequestID: "2", Client: "alice", Model: "llama", Provider: "groq", PromptTokens: 200, CompletionTokens: 100, CostUSD: 0.0002, CreatedAt: t0.Add(time.Hour)},
		{RequestID: "3", Client: "alice", Model: "llama", Provider: ProviderCache, PromptTokens: 100, CompletionTokens: 50, Cached: true, CreatedAt: t0.Add(2 * time.Hour)},
		{RequestID: "4", Client: "alice", Model: "haiku", Provider: "anthropic", PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.00000123, CreatedAt: t0},
		{RequestID: "5", Client: "bob", Model: "llama", Provider: "groq", PromptTokens: 999, CompletionTokens: 999, CostUSD: 9, CreatedAt: t0},
		{RequestID: "6", Client: "alice", Model: "llama", Provider: "groq", PromptTokens: 1, CompletionTokens: 1, CostUSD: 1, CreatedAt: t0.Add(-48 * time.Hour)},
	}
	for _, e := range events {
		require.NoError(t, db.Record(ctx, e))
	}

	got, err := db.Summary(ctx, "alice", t0.Add(-time.Hour), t0.Add(24*time.Hour))
	require.NoError(t, err)

	require.Len(t, got, 3)
	assert.Equal(t, ModelUsage{Model: "haiku", Provider: "anthropic", Requests: 1, PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.00000123}, got[0])
	assert.Equal(t, ModelUsage{Model: "llama", Provider: ProviderCache, Requests: 1, CachedRequests: 1, PromptTokens: 100, CompletionTokens: 50, CostUSD: 0}, got[1])
	assert.Equal(t, "llama", got[2].Model)
	assert.Equal(t, "groq", got[2].Provider)
	assert.Equal(t, 2, got[2].Requests)
	assert.Equal(t, 300, got[2].PromptTokens)
	assert.Equal(t, 150, got[2].CompletionTokens)
	assert.InDelta(t, 0.0003, got[2].CostUSD, 1e-12)
}

func TestPostgres_SummaryIsEmptyForUnknownClient(t *testing.T) {
	db := newTestPostgres(t)

	got, err := db.Summary(context.Background(), "nobody", time.Now().Add(-time.Hour), time.Now())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestPostgres_ToIsExclusive(t *testing.T) {
	db := newTestPostgres(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, db.Record(ctx, Event{RequestID: "1", Client: "alice", Model: "m", Provider: "p", CreatedAt: t0}))

	got, err := db.Summary(ctx, "alice", t0.Add(-time.Hour), t0)
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = db.Summary(ctx, "alice", t0, t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Len(t, got, 1)
}

func TestNewPostgres_Unreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err := NewPostgres(ctx, "postgres://u:p@127.0.0.1:1/db?sslmode=disable&connect_timeout=1")
	require.Error(t, err)
}
