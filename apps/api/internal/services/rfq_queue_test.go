package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestRFQService_ListPassesQueueThreshold(t *testing.T) {
	repo := &fakeRfqRepoManual{}
	service := NewRFQService(&fakeDB{}, repo, nil, nil, nil, nil, nil, nil, nil, nil,
		config.RFQConfig{QueueStaleAfter: 11 * 24 * time.Hour, PipelineTimeout: time.Minute})
	if _, err := service.List(context.Background(), domain.Tenant{AccountID: uuid.New(), BranchID: uuid.New()}, false); err != nil {
		t.Fatal(err)
	}
	if repo.listStaleAfter != 11*24*time.Hour {
		t.Errorf("repository threshold = %v, want 264h", repo.listStaleAfter)
	}
}
