//go:build integration

package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

func TestLoggerDatabaseMetricsFromQueries(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is required for integration tests")
	}
	db, err := repository.NewTenantDB(context.Background(), config.DatabaseConfig{
		URL: url, MaxConns: 1, MinConns: 1, ConnectTimeout: 5 * time.Second,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	var output bytes.Buffer
	router := gin.New()
	router.Use(Logger(slog.New(slog.NewJSONHandler(&output, nil))))
	query := func(c *gin.Context) {
		ctx := c.Request.Context()
		err := db.InTenantTx(ctx, domain.Tenant{AccountID: uuid.New()}, func(q repository.Querier) error {
			_, queryErr := q.Exec(ctx, `SELECT 1`)
			return queryErr
		})
		if err != nil {
			t.Error(err)
			c.AbortWithStatus(http.StatusInternalServerError)
		}
	}
	router.Use(query)
	router.GET("/metrics", query)
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/metrics", nil))
	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["db_queries"] != float64(8) {
		t.Errorf("db_queries = %v, want both transactions' eight statements", entry["db_queries"])
	}
	if duration, ok := entry["db_time"].(float64); !ok || duration <= 0 {
		t.Errorf("db_time = %v, want positive cumulative duration", entry["db_time"])
	}
}
