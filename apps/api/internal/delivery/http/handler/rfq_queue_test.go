package handler

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestToListItemResponse_QueueTiming(t *testing.T) {
	waiting := time.Date(2026, 11, 1, 14, 0, 0, 0, time.UTC)
	activity := waiting.Add(time.Hour)
	for _, stale := range []bool{false, true} {
		response := toListItemResponse(domain.RfqListItem{WaitingSince: waiting, LastActivityAt: activity, Stale: stale})
		body, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]any{"waiting_since": waiting, "last_activity_at": activity, "stale": stale} {
			expected, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			if string(fields[key]) != string(expected) {
				t.Errorf("%s = %s, want %s", key, fields[key], expected)
			}
		}
	}
}
