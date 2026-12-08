package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCompleteIsAtomicAndFenced(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	// Migrations and isolated test schema are prepared by the integration runner.
	queue := "complete-atomic-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
	}()
	job, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{"ok":true}`), MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx, "worker-atomic", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != job.ID {
		t.Fatalf("claimed %s want %s", claimed.ID, job.ID)
	}
	if err = store.Complete(ctx, job.ID, "worker-atomic", claimed.Generation, json.RawMessage(`{"done":true}`)); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetJob(ctx, job.ID)
	if err != nil || got.Status != "completed" {
		t.Fatalf("job=%+v err=%v", got, err)
	}
	attempts, err := store.Attempts(ctx, job.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Status != "completed" {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
	if err = store.Complete(ctx, job.ID, "other-worker", claimed.Generation, json.RawMessage(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale owner completion: %v", err)
	}
}

func TestCompleteRollsBackIfAttemptIsMissing(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "complete-rollback-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
	}()
	job, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx, "worker-rollback", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.pool.Exec(ctx, `DELETE FROM job_attempts WHERE job_id=$1 AND generation=$2`, job.ID, claimed.Generation); err != nil {
		t.Fatal(err)
	}
	if err = store.Complete(ctx, job.ID, "worker-rollback", claimed.Generation, json.RawMessage(`{"done":true}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected missing-attempt rejection, got %v", err)
	}
	got, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || got.Generation != claimed.Generation {
		t.Fatalf("job partially completed: %+v", got)
	}
}
