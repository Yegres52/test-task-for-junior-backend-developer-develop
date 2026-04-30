package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type staticRecurrenceHealthProvider struct {
	snapshot RecurrenceHealthSnapshot
}

func (p staticRecurrenceHealthProvider) Snapshot() RecurrenceHealthSnapshot {
	return p.snapshot
}

func TestRecurrenceHealthHandlerGet(t *testing.T) {
	started := time.Date(2026, 4, 23, 12, 0, 0, 0, time.UTC)
	finished := started.Add(2 * time.Second)

	handler := NewRecurrenceHealthHandler(staticRecurrenceHealthProvider{
		snapshot: RecurrenceHealthSnapshot{
			LastRunStartedAt:     &started,
			LastRunFinishedAt:    &finished,
			LastRunDurationMS:    2000,
			LastProcessedSeries:  3,
			TotalProcessedSeries: 42,
			TotalErrors:          1,
			ConsecutiveErrors:    0,
			LockSkipsTotal:       5,
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/health/recurrence", nil)
	w := httptest.NewRecorder()

	handler.Get(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d, want %d", w.Code, http.StatusOK)
	}

	var payload RecurrenceHealthSnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if payload.LastProcessedSeries != 3 || payload.TotalProcessedSeries != 42 || payload.LockSkipsTotal != 5 {
		t.Fatalf("unexpected payload: %#v", payload)
	}
}
