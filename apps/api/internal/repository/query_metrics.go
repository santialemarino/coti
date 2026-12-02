package repository

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

type queryMetricsKey struct{}
type queryStartKey struct{}

type queryMetrics struct {
	queries atomic.Int64
	elapsed atomic.Int64
}

type requestQueryTracer struct{}

var _ pgx.QueryTracer = requestQueryTracer{}

// WithQueryMetrics starts an independent database measurement scope for a request.
func WithQueryMetrics(ctx context.Context) context.Context {
	return context.WithValue(ctx, queryMetricsKey{}, &queryMetrics{})
}

// QueryMetricsFrom returns completed query count and cumulative duration, or zeros outside a measurement scope.
func QueryMetricsFrom(ctx context.Context) (int, time.Duration) {
	metrics, ok := ctx.Value(queryMetricsKey{}).(*queryMetrics)
	if !ok {
		return 0, 0
	}
	return int(metrics.queries.Load()), time.Duration(metrics.elapsed.Load())
}

func (requestQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if _, ok := ctx.Value(queryMetricsKey{}).(*queryMetrics); !ok {
		return ctx
	}
	return context.WithValue(ctx, queryStartKey{}, time.Now())
}

func (requestQueryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	metrics, ok := ctx.Value(queryMetricsKey{}).(*queryMetrics)
	if !ok {
		return
	}
	start, ok := ctx.Value(queryStartKey{}).(time.Time)
	if !ok {
		return
	}
	metrics.queries.Add(1)
	metrics.elapsed.Add(int64(time.Since(start)))
}
