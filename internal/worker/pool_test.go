package worker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type handlerFunc func(context.Context, []byte) error

func (f handlerFunc) Handle(ctx context.Context, payload []byte) error { return f(ctx, payload) }

func TestPoolBoundsConcurrencyAndRecoversPanic(t *testing.T) {
	var active, maxActive, handled atomic.Int32
	h := handlerFunc(func(_ context.Context, currentPayload []byte) error {
		n := active.Add(1)
		for {
			old := maxActive.Load()
			if n <= old || maxActive.CompareAndSwap(old, n) {
				break
			}
		}
		defer active.Add(-1)
		handled.Add(1)
		if string(currentPayload) == "panic" {
			panic("expected test panic")
		}
		time.Sleep(5 * time.Millisecond)
		return nil
	})
	reg := NewRegistry()
	if err := reg.Register("work", h); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register("work", h); !errors.Is(err, ErrDuplicateTask) {
		t.Fatalf("duplicate registration: %v", err)
	}
	p, err := NewPool(reg, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 13; i++ {
		job := Job{TaskType: "work"}
		if i == 12 {
			job.Payload = []byte("panic")
		}
		for {
			err = p.Submit(ctx, job)
			if !errors.Is(err, ErrQueueFull) {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = p.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if maxActive.Load() > 2 || maxActive.Load() < 2 {
		t.Fatalf("max concurrency=%d", maxActive.Load())
	}
	if handled.Load() != 13 {
		t.Fatalf("handled=%d", handled.Load())
	}
}

func TestPoolCancelsHandlerAtTimeout(t *testing.T) {
	reg := NewRegistry()
	started := make(chan struct{})
	done := make(chan struct{})
	if err := reg.Register("slow", handlerFunc(func(ctx context.Context, _ []byte) error { close(started); <-ctx.Done(); close(done); return ctx.Err() })); err != nil {
		t.Fatal(err)
	}
	p, err := NewPool(reg, 1, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Submit(ctx, Job{TaskType: "slow"}); err != nil {
		t.Fatal(err)
	}
	<-started
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handler did not receive timeout cancellation")
	}
	if err = p.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPoolRejectsSubmissionWhenBufferIsFull(t *testing.T) {
	reg := NewRegistry()
	started := make(chan struct{})
	release := make(chan struct{})
	if err := reg.Register("blocked", handlerFunc(func(context.Context, []byte) error { close(started); <-release; return nil })); err != nil {
		t.Fatal(err)
	}
	p, err := NewPool(reg, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Submit(ctx, Job{TaskType: "blocked"}); err != nil {
		t.Fatal(err)
	}
	<-started
	if err = p.Submit(ctx, Job{TaskType: "blocked"}); err != nil {
		t.Fatal(err)
	}
	if err = p.Submit(ctx, Job{TaskType: "blocked"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("full queue: %v", err)
	}
	close(release)
	if err = p.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPoolRejectsUnknownHandler(t *testing.T) {
	p, err := NewPool(NewRegistry(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Submit(ctx, Job{TaskType: "missing"}); err == nil {
		t.Fatal("expected unknown task error")
	}
	if err = p.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}
