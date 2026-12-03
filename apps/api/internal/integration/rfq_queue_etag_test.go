//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestRfq_ListRespondsToAQueueValidator(t *testing.T) {
	e := newEnv(t)
	account, branch := e.seedAccount(t, "Queue ETag")
	admin := e.seedUser(t, account, domain.UserRoleAdmin)
	token := e.tokenFor(t, admin)
	list := func(tag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/rfqs", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Branch-Id", branch.String())
		req.Header.Set("If-None-Match", tag)
		rec := httptest.NewRecorder()
		e.router.ServeHTTP(rec, req)
		return rec
	}
	first := list("")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || !strings.HasPrefix(tag, "W/") ||
		first.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("initial queue: status=%d headers=%v", first.Code, first.Header())
	}
	same := list(tag)
	if same.Code != http.StatusNotModified || same.Body.Len() != 0 || same.Header().Get("ETag") != tag {
		t.Fatalf("conditional queue: status=%d headers=%v body=%s", same.Code, same.Header(), same.Body)
	}
	e.seedRFQ(t, account, branch)
	changed := list(tag)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Fatalf("updated queue: status=%d headers=%v body=%s", changed.Code, changed.Header(), changed.Body)
	}
}
