package worker

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDurableWorkerExecutesAndPersistsPostgresOutcome(t *testing.T) {
	dsn := os.Getenv("GOQUEUE_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("GOQUEUE_REQUIRE_INTEGRATION") == "1" {
			t.Fatal("GOQUEUE_TEST_DATABASE_URL required")
		}
		t.Skip("PostgreSQL integration test requires GOQUEUE_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cleanupPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupPool.Close()
	queue := "durable-runtime-" + time.Now().UTC().Format("20060102150405.000000000")
	workerID := queue + "-worker"
	defer func() {
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = cleanupPool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
	}()
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	j, _, err := store.Submit(ctx, postgres.Submit{Queue: queue, TaskType: "integration.work", Payload: json.RawMessage(`{"ok":true}`), MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	started := make(chan struct{})
	if err = registry.Register("integration.work", HandlerFunc(func(context.Context, []byte) error { close(started); return nil })); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ID: workerID, Queue: queue, Concurrency: 1, Lease: time.Second, RenewEvery: 100 * time.Millisecond, Poll: 5 * time.Millisecond, PollMax: 20 * time.Millisecond, Timeout: time.Second, RetryBase: time.Second, RetryMax: time.Minute, ShutdownGrace: time.Second}
	runtime, err := NewDurable(store, registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	runDone := make(chan error, 1)
	go func() { runDone <- runtime.Run(runCtx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		got, getErr := store.GetJob(ctx, j.ID)
		if getErr == nil && got.Status == "completed" {
			break
		}
		if getErr != nil && !errors.Is(getErr, postgres.ErrNotFound) {
			t.Fatal(getErr)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("worker never persisted success: %+v %v", got, getErr)
		case <-time.After(5 * time.Millisecond):
		}
	}
	stop()
	select {
	case err = <-runDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("runtime did not stop")
	}
	attempts, err := store.Attempts(ctx, j.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Status != "completed" {
		t.Fatalf("attempt history=%+v err=%v", attempts, err)
	}
	if _, err = store.ClaimQueue(ctx, workerID+"-other", time.Second, queue); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("completed job claimed: %v", err)
	}
}
