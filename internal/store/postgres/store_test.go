package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSubmitIdempotencyComparesCanonicalPayload(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "idempotency-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
	}()
	input := Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{"a":1,"b":2}`), MaxAttempts: 3, IdempotencyScope: "tenant", IdempotencyKey: "same"}
	first, duplicate, err := store.Submit(ctx, input)
	if err != nil || duplicate {
		t.Fatalf("first submission: duplicate=%v err=%v", duplicate, err)
	}
	input.Payload = json.RawMessage(`{"b":2,"a":1}`)
	second, duplicate, err := store.Submit(ctx, input)
	if err != nil || !duplicate || second.ID != first.ID {
		t.Fatalf("equivalent submission: job=%+v duplicate=%v err=%v", second, duplicate, err)
	}
	input.Payload = json.RawMessage(`{"a":9}`)
	if _, _, err = store.Submit(ctx, input); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflicting payload: %v", err)
	}
}

func TestConcurrentIdempotentSubmissionsReturnOneJob(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "idempotency-concurrent-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
	}()
	const n = 12
	var wg sync.WaitGroup
	ids := make(chan string, n)
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, _, submitErr := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{"value":1}`), IdempotencyScope: queue, IdempotencyKey: "same"})
			if submitErr != nil {
				errs <- submitErr
				return
			}
			ids <- job.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for submitErr := range errs {
		t.Fatal(submitErr)
	}
	var first string
	for id := range ids {
		if first == "" {
			first = id
		} else if id != first {
			t.Fatalf("concurrent submissions returned different jobs: %s, %s", first, id)
		}
	}
	var count int
	if err = store.pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE queue_id=$1`, queue).Scan(&count); err != nil || count != 1 {
		t.Fatalf("job count=%d err=%v, want one", count, err)
	}
}

func TestClaimSkipsJobsAtMaximumAttempts(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "claim-max-attempts-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, queue+"-worker")
	}()
	exhausted, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{"exhausted":true}`), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	eligible, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{"eligible":true}`), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET attempts=max_attempts WHERE id=$1`, exhausted.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx, queue+"-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != eligible.ID {
		t.Fatalf("claimed exhausted job %s; want eligible job %s", claimed.ID, eligible.ID)
	}
}

func TestClaimRespectsScheduleAndQueuePause(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "claim-eligibility-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, queue+"-worker")
	}()
	job, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 3, RunAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	worker := queue + "-worker"
	if _, err = store.Claim(ctx, worker, time.Minute); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("future scheduled job claimed: %v", err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET run_at=now()-interval '1 second',status='pending' WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.SetPaused(ctx, queue, true); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Claim(ctx, worker, time.Minute); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("paused queue job claimed: %v", err)
	}
	if err = store.SetPaused(ctx, queue, false); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx, worker, time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("resumed queue: job=%+v err=%v", claimed, err)
	}
}

func TestConcurrentClaimsNeverReturnTheSameJob(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "claim-concurrent-" + time.Now().UTC().Format("20060102150405.000000000")
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id LIKE $1`, queue+"-%")
	}()
	job, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	const n = 12
	results := make(chan Job, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			claimed, claimErr := store.Claim(ctx, fmt.Sprintf("%s-%d", queue, i), time.Minute)
			if claimErr != nil {
				errs <- claimErr
				return
			}
			results <- claimed
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for claimErr := range errs {
		if !errors.Is(claimErr, pgx.ErrNoRows) {
			t.Fatal(claimErr)
		}
	}
	var claims []Job
	for got := range results {
		claims = append(claims, got)
	}
	if len(claims) != 1 || claims[0].ID != job.ID {
		t.Fatalf("claims=%+v, want exactly one claim for %s", claims, job.ID)
	}
	attempts, err := store.Attempts(ctx, job.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
}

func TestRenewLeaseRequiresCurrentLiveOwnership(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "renew-lease-" + time.Now().UTC().Format("20060102150405.000000000")
	worker := queue + "-worker"
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, worker)
	}()
	job, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx, worker, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.RenewLease(ctx, job.ID, worker, claimed.Generation, time.Minute); err != nil {
		t.Fatalf("valid renewal: %v", err)
	}
	if err = store.RenewLease(ctx, job.ID, "stale-worker", claimed.Generation, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale owner renewal: %v", err)
	}
	if err = store.RenewLease(ctx, job.ID, worker, claimed.Generation-1, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale generation renewal: %v", err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, job.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.RenewLease(ctx, job.ID, worker, claimed.Generation, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired lease renewal: %v", err)
	}
	if _, err = store.Claim(ctx, worker+"-next", time.Minute); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expired job must await atomic recovery: %v", err)
	}
	if n, recoverErr := store.RecoverExpired(ctx, 1, queue, time.Millisecond, time.Second); recoverErr != nil || n != 1 {
		t.Fatalf("recovery count=%d err=%v", n, recoverErr)
	}
	if err = store.RenewLease(ctx, job.ID, worker, claimed.Generation, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old generation renewal after reclaim: %v", err)
	}
}

func TestClaimQueueOnlyClaimsItsQueue(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	suffix := time.Now().UTC().Format("20060102150405.000000000")
	queueA, queueB := "claim-scope-a-"+suffix, "claim-scope-b-"+suffix
	for _, q := range []string{queueA, queueB} {
		if err = store.CreateQueue(ctx, q, 2); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, q := range []string{queueA, queueB} {
			_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, q)
			_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, q)
		}
	}()
	jobB, _, err := store.Submit(ctx, Submit{Queue: queueB, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.ClaimQueue(ctx, "scoped-worker", time.Minute, queueA); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("worker for queue A claimed queue B job: %v", err)
	}
	got, err := store.ClaimQueue(ctx, "scoped-worker", time.Minute, queueB)
	if err != nil || got.ID != jobB.ID || got.Queue != queueB {
		t.Fatalf("scoped claim=%+v err=%v", got, err)
	}
}

func TestRecoverExpiredFinalizesAttemptAndDeadLettersExhaustion(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "recover-expired-" + time.Now().UTC().Format("20060102150405.000000000")
	worker := queue + "-worker"
	if err = store.CreateQueue(ctx, queue, 1); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, worker)
	}()
	j, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimQueue(ctx, worker, time.Second, queue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, j.ID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	counts := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, e := store.RecoverExpired(ctx, 10, queue, time.Millisecond, time.Second)
			counts <- n
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	close(counts)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	total := 0
	for n := range counts {
		total += n
	}
	if total != 1 {
		t.Fatalf("recovery count=%d, want exactly one", total)
	}
	got, err := store.GetJob(ctx, j.ID)
	if err != nil || got.Status != "dead_lettered" || got.Generation != claimed.Generation {
		t.Fatalf("job=%+v err=%v", got, err)
	}
	attempts, err := store.Attempts(ctx, j.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Status != "dead_lettered" {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
	if err = store.Complete(ctx, j.ID, worker, claimed.Generation, json.RawMessage(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale completion accepted: %v", err)
	}
}

func TestRecoverExpiredSchedulesRetryWhenBudgetRemains(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "recover-retry-" + time.Now().UTC().Format("20060102150405.000000000")
	worker := queue + "-worker"
	if err = store.CreateQueue(ctx, queue, 2); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, worker)
	}()
	j, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.ClaimQueue(ctx, worker, time.Second, queue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, j.ID); err != nil {
		t.Fatal(err)
	}
	n, err := store.RecoverExpired(ctx, 10, queue, time.Millisecond, time.Second)
	if err != nil || n != 1 {
		t.Fatalf("recovered=%d err=%v", n, err)
	}
	got, err := store.GetJob(ctx, j.ID)
	if err != nil || got.Status != "retry_wait" || got.Attempts != 1 || got.RunAt.Before(time.Now()) {
		t.Fatalf("job=%+v err=%v", got, err)
	}
	attempts, err := store.Attempts(ctx, j.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Status != "retry_wait" || attempts[0].Generation != first.Generation {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
	if _, err = store.ClaimQueue(ctx, worker+"-next", time.Second, queue); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("retry claimed before eligible time: %v", err)
	}
}

func TestFailAttemptPersistsRetryAndDeadLettersExhaustion(t *testing.T) {
	dsn := integrationDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := "fail-attempt-" + time.Now().UTC().Format("20060102150405.000000000")
	worker := queue + "-worker"
	if err = store.CreateQueue(ctx, queue, 3); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM jobs WHERE queue_id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM queues WHERE id=$1`, queue)
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM workers WHERE id=$1`, worker)
	}()
	j, _, err := store.Submit(ctx, Submit{Queue: queue, TaskType: "test", Payload: json.RawMessage(`{}`), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Claim(ctx, worker, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	retryAt := time.Now().UTC().Add(time.Minute)
	if err = store.FailAttempt(ctx, j.ID, worker, first.Generation, "first failure", true, retryAt); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetJob(ctx, j.ID)
	if err != nil || got.Status != "retry_wait" || got.RunAt.Sub(retryAt) > time.Microsecond || got.RunAt.Sub(retryAt) < -time.Microsecond {
		t.Fatalf("retry state: job=%+v err=%v", got, err)
	}
	if _, err = store.Claim(ctx, worker+"-early", time.Minute); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("premature retry claimed: %v", err)
	}
	if _, err = store.pool.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE id=$1`, j.ID); err != nil {
		t.Fatal(err)
	}
	second, err := store.Claim(ctx, worker, time.Minute)
	if err != nil || second.Attempts != 2 {
		t.Fatalf("second attempt: job=%+v err=%v", second, err)
	}
	if err = store.FailAttempt(ctx, j.ID, worker, second.Generation, "final\nsecret", true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetJob(ctx, j.ID)
	if err != nil || got.Status != "dead_lettered" {
		t.Fatalf("exhausted state: job=%+v err=%v", got, err)
	}
	attempts, err := store.Attempts(ctx, j.ID)
	if err != nil || len(attempts) != 2 || attempts[1].Status != "dead_lettered" || attempts[1].ErrorSummary == nil || strings.Contains(*attempts[1].ErrorSummary, "\n") {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
	if _, err = store.Claim(ctx, worker+"-final", time.Minute); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("exhausted job claimed again: %v", err)
	}
}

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
