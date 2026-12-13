package hwlock

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewIsUnlocked(t *testing.T) {
	l := New()
	held, holder, since := l.Status()
	if held {
		t.Error("expected new lock to be unheld")
	}
	if holder != "" {
		t.Errorf("expected empty holder, got %q", holder)
	}
	if !since.IsZero() {
		t.Errorf("expected zero time, got %v", since)
	}
}

func TestTryAcquireAndRelease(t *testing.T) {
	l := New()

	// Acquire should succeed
	if err := l.TryAcquire("test op"); err != nil {
		t.Fatalf("TryAcquire failed: %v", err)
	}

	held, holder, since := l.Status()
	if !held {
		t.Error("expected lock to be held after acquire")
	}
	if holder != "test op" {
		t.Errorf("expected holder 'test op', got %q", holder)
	}
	if since.IsZero() {
		t.Error("expected non-zero since time")
	}

	// Release
	l.Release()
	held, holder, since = l.Status()
	if held {
		t.Error("expected lock to be unheld after release")
	}
	if holder != "" {
		t.Errorf("expected empty holder after release, got %q", holder)
	}
	if !since.IsZero() {
		t.Errorf("expected zero time after release, got %v", since)
	}
}

func TestDoubleAcquireRejected(t *testing.T) {
	l := New()

	if err := l.TryAcquire("first op"); err != nil {
		t.Fatalf("first TryAcquire failed: %v", err)
	}

	err := l.TryAcquire("second op")
	if err == nil {
		t.Fatal("expected error on double acquire")
	}
	if !errors.Is(err, ErrHardwareBusy) {
		t.Errorf("expected ErrHardwareBusy, got: %v", err)
	}
	if !strings.Contains(err.Error(), "first op") {
		t.Errorf("expected error to mention current holder, got: %v", err)
	}

	// Lock should still be held by the first op
	held, holder, _ := l.Status()
	if !held || holder != "first op" {
		t.Errorf("expected lock still held by 'first op', got held=%v holder=%q", held, holder)
	}
}

func TestReleaseAndReacquire(t *testing.T) {
	l := New()

	if err := l.TryAcquire("op A"); err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	l.Release()

	// Should be able to acquire again with a different holder
	if err := l.TryAcquire("op B"); err != nil {
		t.Fatalf("reacquire failed: %v", err)
	}

	held, holder, _ := l.Status()
	if !held || holder != "op B" {
		t.Errorf("expected held by 'op B', got held=%v holder=%q", held, holder)
	}
	l.Release()
}

func TestDoubleReleaseIsSafe(t *testing.T) {
	l := New()

	if err := l.TryAcquire("op"); err != nil {
		t.Fatalf("acquire failed: %v", err)
	}
	l.Release()
	l.Release() // should not panic

	held, _, _ := l.Status()
	if held {
		t.Error("expected unheld after double release")
	}
}

func TestReleaseWithoutAcquireIsSafe(t *testing.T) {
	l := New()
	l.Release() // should not panic

	held, _, _ := l.Status()
	if held {
		t.Error("expected unheld")
	}
}

func TestConcurrentAccess(t *testing.T) {
	l := New()
	const goroutines = 50

	var wg sync.WaitGroup
	acquired := make(chan string, goroutines)

	wg.Add(goroutines)
	for i := range goroutines {
		go func(id int) {
			defer wg.Done()
			err := l.TryAcquire("worker")
			if err == nil {
				acquired <- "ok"
				// Hold for a tiny bit then release
				time.Sleep(time.Millisecond)
				l.Release()
			}
		}(i)
	}

	wg.Wait()
	close(acquired)

	// At least one goroutine should have acquired the lock
	count := 0
	for range acquired {
		count++
	}
	if count == 0 {
		t.Error("expected at least one goroutine to acquire the lock")
	}
}

func TestStatusTimestamp(t *testing.T) {
	l := New()
	before := time.Now()
	if err := l.TryAcquire("timed op"); err != nil {
		t.Fatalf("acquire failed: %v", err)
	}
	after := time.Now()

	_, _, since := l.Status()
	if since.Before(before) || since.After(after) {
		t.Errorf("expected since between %v and %v, got %v", before, after, since)
	}
	l.Release()
}
