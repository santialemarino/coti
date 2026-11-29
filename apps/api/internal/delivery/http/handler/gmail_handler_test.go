package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

type fakeGmailAuthorization struct {
	branch uuid.UUID
	err    error
	calls  int
}

func (f *fakeGmailAuthorization) Start(context.Context, domain.Tenant, uuid.UUID) (string, error) {
	return "", nil
}

func (f *fakeGmailAuthorization) Complete(context.Context, string, string) (uuid.UUID, error) {
	f.calls++
	return f.branch, f.err
}

func gmailCallback(t *testing.T, authorization *fakeGmailAuthorization, query string) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/gmail/callback?"+query, nil)
	NewGmailHandler(authorization, "https://backoffice.example/").Callback(c)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", recorder.Code)
	}
	return recorder.Header().Get("Location")
}

// The seller lands back on the branch they connected, whatever the outcome once the branch is known.
func TestGmailHandler_CallbackReturnsToTheBranch(t *testing.T) {
	branch := uuid.New()
	for name, tc := range map[string]struct {
		authorization *fakeGmailAuthorization
		query, want   string
	}{
		"connected": {&fakeGmailAuthorization{branch: branch}, "state=s&code=c",
			"https://backoffice.example/settings/branches/" + branch.String() + "?gmail=connected"},
		"refused mailbox": {&fakeGmailAuthorization{branch: branch, err: errors.New("mismatch")},
			"state=s&code=c",
			"https://backoffice.example/settings/branches/" + branch.String() + "?gmail=failed"},
		"unknown state": {&fakeGmailAuthorization{err: domain.ErrNotFound}, "state=s&code=c",
			"https://backoffice.example/settings/branches?gmail=failed"},
		"denied at Google": {&fakeGmailAuthorization{branch: branch}, "error=access_denied",
			"https://backoffice.example/settings/branches?gmail=failed"},
	} {
		if got := gmailCallback(t, tc.authorization, tc.query); got != tc.want {
			t.Errorf("%s: redirect = %q, want %q", name, got, tc.want)
		}
	}
}
