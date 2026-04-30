package postgres

import (
	"context"
	"testing"
	"time"
)

func TestTryWithAdvisoryLockSerializesCalls(t *testing.T) {
	pool := openIntegrationPoolOrSkip(t)
	defer pool.Close()

	lockKey := time.Now().UTC().UnixNano()
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		locked, err := TryWithAdvisoryLock(ctx, pool, lockKey, func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
		if err != nil {
			firstDone <- err
			return
		}
		if !locked {
			firstDone <- context.DeadlineExceeded
			return
		}
		firstDone <- nil
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first lock holder did not enter critical section")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	secondExecuted := false
	locked, err := TryWithAdvisoryLock(ctx, pool, lockKey, func(context.Context) error {
		secondExecuted = true
		return nil
	})
	if err != nil {
		t.Fatalf("second lock attempt failed: %v", err)
	}
	if locked {
		t.Fatalf("expected second lock attempt to be skipped")
	}
	if secondExecuted {
		t.Fatalf("second critical section must not execute when lock is not acquired")
	}

	close(release)

	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first lock holder failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first lock holder did not complete")
	}
}
