package handlers

import (
	"net/http"
	"time"
)

type RecurrenceHealthSnapshot struct {
	LastRunStartedAt     *time.Time `json:"last_run_started_at,omitempty"`
	LastRunFinishedAt    *time.Time `json:"last_run_finished_at,omitempty"`
	LastRunDurationMS    int64      `json:"last_run_duration_ms"`
	LastProcessedSeries  int        `json:"last_processed_series"`
	TotalProcessedSeries int64      `json:"total_processed_series"`
	TotalErrors          int64      `json:"total_errors"`
	ConsecutiveErrors    int64      `json:"consecutive_errors"`
	LastError            string     `json:"last_error,omitempty"`
	LockSkipsTotal       int64      `json:"lock_skips_total"`
}

type RecurrenceHealthProvider interface {
	Snapshot() RecurrenceHealthSnapshot
}

type RecurrenceHealthHandler struct {
	provider RecurrenceHealthProvider
}

func NewRecurrenceHealthHandler(provider RecurrenceHealthProvider) *RecurrenceHealthHandler {
	return &RecurrenceHealthHandler{provider: provider}
}

func (h *RecurrenceHealthHandler) Get(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.provider.Snapshot())
}
