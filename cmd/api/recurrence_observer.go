package main

import (
	"sync"
	"time"

	httphandlers "example.com/taskservice/internal/transport/http/handlers"
)

type recurrenceGenerationObserver struct {
	mu       sync.RWMutex
	now      func() time.Time
	snapshot httphandlers.RecurrenceHealthSnapshot
}

func newRecurrenceGenerationObserver(now func() time.Time) *recurrenceGenerationObserver {
	return &recurrenceGenerationObserver{now: now}
}

func (o *recurrenceGenerationObserver) Snapshot() httphandlers.RecurrenceHealthSnapshot {
	o.mu.RLock()
	defer o.mu.RUnlock()

	copySnapshot := o.snapshot
	copySnapshot.LastRunStartedAt = copyTimePtr(copySnapshot.LastRunStartedAt)
	copySnapshot.LastRunFinishedAt = copyTimePtr(copySnapshot.LastRunFinishedAt)
	return copySnapshot
}

func (o *recurrenceGenerationObserver) markStart(startedAt time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()

	started := startedAt
	o.snapshot.LastRunStartedAt = &started
}

func (o *recurrenceGenerationObserver) markSuccess(startedAt time.Time, processedSeries int) {
	finishedAt := o.now()

	o.mu.Lock()
	defer o.mu.Unlock()

	finished := finishedAt
	o.snapshot.LastRunFinishedAt = &finished
	o.snapshot.LastRunDurationMS = safeDurationMS(startedAt, finishedAt)
	o.snapshot.LastProcessedSeries = processedSeries
	o.snapshot.TotalProcessedSeries += int64(processedSeries)
	o.snapshot.LastError = ""
	o.snapshot.ConsecutiveErrors = 0
}

func (o *recurrenceGenerationObserver) markError(startedAt time.Time, err error) {
	finishedAt := o.now()

	o.mu.Lock()
	defer o.mu.Unlock()

	finished := finishedAt
	o.snapshot.LastRunFinishedAt = &finished
	o.snapshot.LastRunDurationMS = safeDurationMS(startedAt, finishedAt)
	o.snapshot.TotalErrors++
	o.snapshot.ConsecutiveErrors++
	o.snapshot.LastError = err.Error()
}

func (o *recurrenceGenerationObserver) markLockSkipped(startedAt time.Time) {
	finishedAt := o.now()

	o.mu.Lock()
	defer o.mu.Unlock()

	finished := finishedAt
	o.snapshot.LastRunFinishedAt = &finished
	o.snapshot.LastRunDurationMS = safeDurationMS(startedAt, finishedAt)
	o.snapshot.LockSkipsTotal++
}

func safeDurationMS(startedAt, finishedAt time.Time) int64 {
	if finishedAt.Before(startedAt) {
		return 0
	}
	return finishedAt.Sub(startedAt).Milliseconds()
}

func copyTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}
