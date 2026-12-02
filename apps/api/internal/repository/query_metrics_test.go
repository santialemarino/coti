package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestQueryMetricsCompletedQueries(t *testing.T) {
	ctx := WithQueryMetrics(context.Background())
	tracer := requestQueryTracer{}
	for range 3 {
		queryCtx := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{})
		queryCtx = context.WithValue(queryCtx, queryStartKey{}, time.Now().Add(-time.Second))
		tracer.TraceQueryEnd(queryCtx, nil, pgx.TraceQueryEndData{Err: errors.New("query failed")})
	}
	count, elapsed := QueryMetricsFrom(ctx)
	if count != 3 || elapsed < 3*time.Second {
		t.Fatalf("metrics = (%d, %s), want three completed attempts and their duration", count, elapsed)
	}
}

func TestQueryMetricsWithoutScope(t *testing.T) {
	ctx := context.Background()
	tracer := requestQueryTracer{}
	if got := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{}); got != ctx {
		t.Fatal("unmeasured query changed its context")
	}
	tracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})
	count, elapsed := QueryMetricsFrom(ctx)
	if count != 0 || elapsed != 0 {
		t.Fatalf("unmeasured metrics = (%d, %s), want zeros", count, elapsed)
	}
}

func TestQueryMetricsConcurrentScopes(t *testing.T) {
	parent := WithQueryMetrics(context.Background())
	scopes := []context.Context{WithQueryMetrics(parent), WithQueryMetrics(parent)}
	tracer := requestQueryTracer{}
	var workers sync.WaitGroup
	for _, ctx := range scopes {
		for range 32 {
			workers.Go(func() {
				for range 50 {
					queryCtx := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{})
					queryCtx = context.WithValue(queryCtx, queryStartKey{}, time.Now().Add(-time.Second))
					tracer.TraceQueryEnd(queryCtx, nil, pgx.TraceQueryEndData{})
				}
			})
		}
	}
	workers.Wait()
	for _, ctx := range scopes {
		count, elapsed := QueryMetricsFrom(ctx)
		if count != 1600 || elapsed <= 0 {
			t.Errorf("scope metrics = (%d, %s), want 1600 and positive duration", count, elapsed)
		}
	}
	if count, elapsed := QueryMetricsFrom(parent); count != 0 || elapsed != 0 {
		t.Errorf("parent metrics = (%d, %s), child scopes leaked", count, elapsed)
	}
}
