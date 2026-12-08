package worker

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
	"github.com/jackc/pgx/v5"
)

type durableFake struct {
	mu        sync.Mutex
	job       postgres.Job
	claimed   bool
	completed int
	failed    int
	failure   string
	retryable bool
	retryAt   time.Time
	renewed   int
}

func (f *durableFake) Claim(_ context.Context, _ string, _ time.Duration) (postgres.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimed {
		return postgres.Job{}, pgx.ErrNoRows
	}
	f.claimed = true
	return f.job, nil
}
func (f *durableFake) ClaimQueue(ctx context.Context, worker string, lease time.Duration, _ string) (postgres.Job, error) {
	return f.Claim(ctx, worker, lease)
}
func (f *durableFake) Complete(_ context.Context, _, _ string, _ int64, _ json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completed++
	return nil
}
func (f *durableFake) FailAttempt(_ context.Context, _, _ string, _ int64, s string, r bool, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed++
	f.failure = s
	f.retryable = r
	f.retryAt = at
	return nil
}
func (f *durableFake) RenewLease(_ context.Context, _, _ string, _ int64, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renewed++
	return nil
}
func (f *durableFake) RecoverExpired(context.Context, int, string, time.Duration, time.Duration) (int, error) {
	return 0, nil
}

func TestDurableConfigRejectsInvalidLeaseAndCapacity(t *testing.T) {
	r := NewRegistry()
	for name, cfg := range map[string]Config{
		"empty worker id":              {Concurrency: 1, Lease: time.Second, RenewEvery: time.Millisecond, Poll: time.Millisecond, PollMax: time.Second, Timeout: time.Second, RetryBase: time.Millisecond, RetryMax: time.Second, ShutdownGrace: time.Second},
		"renew not shorter than lease": {ID: "w", Concurrency: 1, Lease: time.Second, RenewEvery: time.Second, Poll: time.Millisecond, PollMax: time.Second, Timeout: time.Second, RetryBase: time.Millisecond, RetryMax: time.Second, ShutdownGrace: time.Second},
		"invalid concurrency":          {ID: "w", Concurrency: 0, Lease: time.Second, RenewEvery: time.Millisecond, Poll: time.Millisecond, PollMax: time.Second, Timeout: time.Second, RetryBase: time.Millisecond, RetryMax: time.Second, ShutdownGrace: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewDurable(&durableFake{}, r, cfg); err == nil {
				t.Fatal("expected invalid config rejection")
			}
		})
	}
}

func TestDurableWorkerRenewsLeaseDuringExecution(t *testing.T) {
	f := &durableFake{job: postgres.Job{ID: "lease-job", TaskType: "work", MaxAttempts: 1, Attempts: 1, Generation: 1}}
	registry := NewRegistry()
	started, release := make(chan struct{}), make(chan struct{})
	if err := registry.Register("work", HandlerFunc(func(context.Context, []byte) error { close(started); <-release; return nil })); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ID: "lease-worker", Concurrency: 1, Lease: 100 * time.Millisecond, RenewEvery: 10 * time.Millisecond, Poll: time.Millisecond, PollMax: time.Millisecond, Timeout: time.Second, RetryBase: time.Millisecond, RetryMax: time.Second, ShutdownGrace: time.Second}
	runtime, err := NewDurable(f, registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx) }()
	<-started
	deadline := time.After(time.Second)
	for {
		f.mu.Lock()
		renewed := f.renewed
		f.mu.Unlock()
		if renewed > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("runtime did not renew lease")
		case <-time.After(time.Millisecond):
		}
	}
	close(release)
	deadline = time.After(time.Second)
	for {
		f.mu.Lock()
		completed := f.completed
		f.mu.Unlock()
		if completed > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("runtime did not persist completion")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDurableWorkerPersistsHandlerOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		err                    error
		wantComplete, wantFail int
		retryable              bool
	}{
		{name: "success", wantComplete: 1},
		{name: "retryable", err: RetryableError{Err: errors.New("try again")}, wantFail: 1, retryable: true},
		{name: "permanent", err: PermanentError{Err: errors.New("invalid")}, wantFail: 1},
		{name: "unknown defaults permanent", err: errors.New("unknown"), wantFail: 1},
		{name: "panic", wantFail: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &durableFake{job: postgres.Job{ID: "job-1", Queue: "default", TaskType: "work", Payload: json.RawMessage(`{}`), Attempts: 1, MaxAttempts: 3, Generation: 7}}
			r := NewRegistry()
			if err := r.Register("work", handlerFunc(func(context.Context, []byte) error {
				if tc.name == "panic" {
					panic("private payload")
				}
				return tc.err
			})); err != nil {
				t.Fatal(err)
			}
			cfg := Config{ID: "worker-1", Concurrency: 1, Lease: time.Second, RenewEvery: 100 * time.Millisecond, Poll: time.Millisecond, PollMax: time.Millisecond, Timeout: time.Second, RetryBase: time.Second, RetryMax: time.Second, ShutdownGrace: time.Second}
			d, err := NewDurable(f, r, cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- d.Run(ctx) }()
			deadline := time.After(time.Second)
			for {
				f.mu.Lock()
				finished := f.completed+f.failed > 0
				f.mu.Unlock()
				if finished {
					break
				}
				select {
				case <-deadline:
					t.Fatal("worker did not finalize outcome")
				case <-time.After(time.Millisecond):
				}
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("worker shutdown timeout")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.completed != tc.wantComplete || f.failed != tc.wantFail || f.retryable != tc.retryable {
				t.Fatalf("completed=%d failed=%d retryable=%v", f.completed, f.failed, f.retryable)
			}
			if tc.retryable && !f.retryAt.After(time.Now()) {
				t.Fatalf("retry time not in future: %v", f.retryAt)
			}
			if tc.name == "panic" && f.failure == "" {
				t.Fatal("panic outcome not persisted")
			}
		})
	}
}
