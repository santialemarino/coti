package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLoggerDatabaseMetrics(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var output bytes.Buffer
			router := gin.New()
			router.Use(RequestID(), Logger(slog.New(slog.NewJSONHandler(&output, nil))))
			router.GET("/metrics", func(c *gin.Context) { c.Status(status) })
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			var entry map[string]any
			if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
				t.Fatal(err)
			}
			if count, ok := entry["db_queries"].(float64); !ok || count != 0 {
				t.Errorf("db_queries = %v, want zero", entry["db_queries"])
			}
			if duration, ok := entry["db_time"].(float64); !ok || duration != 0 {
				t.Errorf("db_time = %v, want zero", entry["db_time"])
			}
			if entry["status"] != float64(status) || entry["request_id"] == "" {
				t.Errorf("missing request metadata: %v", entry)
			}
		})
	}
}
