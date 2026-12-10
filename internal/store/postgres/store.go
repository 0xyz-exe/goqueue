package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/0xyz-exe/goqueue/internal/job"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrIdempotencyConflict = errors.New("idempotency key reused with different payload")
var ErrNotFound = errors.New("job or queue not found")

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type Store struct{ pool *pgxpool.Pool }
type Job struct {
	ID          string          `json:"id"`
	Queue       string          `json:"queue"`
	TaskType    string          `json:"task_type"`
	Payload     json.RawMessage `json:"payload"`
	Status      string          `json:"status"`
	Priority    int             `json:"priority"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	RunAt       time.Time       `json:"run_at"`
	CreatedAt   time.Time       `json:"created_at"`
	WorkerID    *string         `json:"worker_id,omitempty"`
	Generation  int64           `json:"generation"`
}
type DashboardStats struct {
	Queues        int            `json:"queues"`
	JobsByState   map[string]int `json:"jobs_by_state"`
	ActiveWorkers int            `json:"active_workers"`
}

func (s *Store) DashboardStats(ctx context.Context) (DashboardStats, error) {
	stats := DashboardStats{JobsByState: make(map[string]int)}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM queues`).Scan(&stats.Queues); err != nil {
		return stats, err
	}
	rows, err := s.pool.Query(ctx, `SELECT status,count(*) FROM jobs GROUP BY status`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var count int
		if err = rows.Scan(&state, &count); err != nil {
			return stats, err
		}
		stats.JobsByState[state] = count
	}
	if err = rows.Err(); err != nil {
		return stats, err
	}
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM workers WHERE last_heartbeat_at > now()-interval '30 seconds'`).Scan(&stats.ActiveWorkers)
	return stats, err
}

type Attempt struct {
	Generation   int64      `json:"generation"`
	WorkerID     string     `json:"worker_id"`
	Status       string     `json:"status"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	ErrorSummary *string    `json:"error_summary,omitempty"`
}

type Submit struct {
	Queue            string          `json:"queue"`
	TaskType         string          `json:"task_type"`
	Payload          json.RawMessage `json:"payload"`
	Priority         int             `json:"priority"`
	MaxAttempts      int             `json:"max_attempts"`
	RunAt            time.Time       `json:"run_at"`
	IdempotencyScope string          `json:"idempotency_scope,omitempty"`
	IdempotencyKey   string          `json:"idempotency_key,omitempty"`
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 20
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}
func (s *Store) Close()                         { s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) CreateQueue(ctx context.Context, id string, attempts int) error {
	if attempts == 0 {
		attempts = 5
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO queues(id,max_attempts) VALUES($1,$2) ON CONFLICT(id) DO NOTHING`, id, attempts)
	return err
}
func (s *Store) ListQueues(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,paused,max_attempts,created_at FROM queues ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id string
		var paused bool
		var max int
		var created time.Time
		if err = rows.Scan(&id, &paused, &max, &created); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "paused": paused, "max_attempts": max, "created_at": created})
	}
	return out, rows.Err()
}
func (s *Store) SetPaused(ctx context.Context, id string, paused bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE queues SET paused=$2 WHERE id=$1`, id, paused)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
func (s *Store) Submit(ctx context.Context, in Submit) (Job, bool, error) {
	var j Job
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(in.Payload))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return j, false, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return j, false, errors.New("payload must contain one JSON value")
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return j, false, err
	}
	payload := []byte(in.Payload)
	hash := sha256.Sum256(canonical)
	if in.MaxAttempts == 0 {
		in.MaxAttempts = 5
	}
	if in.RunAt.IsZero() {
		in.RunAt = time.Now().UTC()
	}
	if in.IdempotencyKey != "" {
		if in.IdempotencyScope == "" {
			return j, false, errors.New("idempotency scope required")
		}
		var oldHash []byte
		err = s.pool.QueryRow(ctx, `SELECT id::text,queue_id,task_type,payload,status,priority,attempts,max_attempts,run_at,created_at,worker_id,generation,payload_hash FROM jobs WHERE idempotency_scope=$1 AND idempotency_key=$2`, in.IdempotencyScope, in.IdempotencyKey).Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.WorkerID, &j.Generation, &oldHash)
		if err == nil {
			if string(oldHash) != string(hash[:]) {
				return Job{}, false, ErrIdempotencyConflict
			}
			return j, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return j, false, err
		}
	}
	id := uuid.NewString()
	err = s.pool.QueryRow(ctx, `INSERT INTO jobs(id,queue_id,task_type,payload,payload_hash,priority,status,attempts,max_attempts,run_at,idempotency_scope,idempotency_key)
		SELECT $1,q.id,$3,$4,$5,$6,CASE WHEN $7>now() THEN 'scheduled' ELSE 'pending' END,0,$8,$7,NULLIF($9,''),NULLIF($10,'') FROM queues q WHERE q.id=$2 RETURNING id::text,queue_id,task_type,payload,status,priority,attempts,max_attempts,run_at,created_at,worker_id,generation`, id, in.Queue, in.TaskType, payload, hash[:], in.Priority, in.RunAt.UTC(), in.MaxAttempts, in.IdempotencyScope, in.IdempotencyKey).Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.WorkerID, &j.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, false, ErrNotFound
	}
	if err != nil && in.IdempotencyKey != "" { // Resolve a concurrent same-key insert.
		var oldHash []byte
		e := s.pool.QueryRow(ctx, `SELECT id::text,queue_id,task_type,payload,status,priority,attempts,max_attempts,run_at,created_at,worker_id,generation,payload_hash FROM jobs WHERE idempotency_scope=$1 AND idempotency_key=$2`, in.IdempotencyScope, in.IdempotencyKey).Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.WorkerID, &j.Generation, &oldHash)
		if e == nil {
			if string(oldHash) != string(hash[:]) {
				return Job{}, false, ErrIdempotencyConflict
			}
			return j, true, nil
		}
	}
	return j, false, err
}
func payloadHashBytes(v any) []byte { b, _ := v.([]byte); return b }
func (s *Store) GetJob(ctx context.Context, id string) (Job, error) {
	var j Job
	err := s.pool.QueryRow(ctx, `SELECT id::text,queue_id,task_type,payload,status,priority,attempts,max_attempts,run_at,created_at,worker_id,generation FROM jobs WHERE id=$1`, id).Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.WorkerID, &j.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, err
}
func (s *Store) ListJobs(ctx context.Context, limit, offset int) ([]Job, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,queue_id,task_type,payload,status,priority,attempts,max_attempts,run_at,created_at,worker_id,generation FROM jobs ORDER BY created_at DESC,id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var j Job
		if err = rows.Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.WorkerID, &j.Generation); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
func (s *Store) Cancel(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE jobs SET status='cancelled',updated_at=now(),completed_at=now() WHERE id=$1 AND status IN ('pending','scheduled','retry_wait')`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
func (s *Store) Attempts(ctx context.Context, id string) ([]Attempt, error) {
	rows, err := s.pool.Query(ctx, `SELECT generation,worker_id,status,started_at,finished_at,error_summary FROM job_attempts WHERE job_id=$1 ORDER BY generation`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attempt{}
	for rows.Next() {
		var a Attempt
		if err = rows.Scan(&a.Generation, &a.WorkerID, &a.Status, &a.StartedAt, &a.FinishedAt, &a.ErrorSummary); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Store) Claim(ctx context.Context, worker string, lease time.Duration) (Job, error) {
	return s.claim(ctx, worker, lease, "")
}

func (s *Store) ClaimQueue(ctx context.Context, worker string, lease time.Duration, queue string) (Job, error) {
	if queue == "" {
		return Job{}, errors.New("queue is required")
	}
	return s.claim(ctx, worker, lease, queue)
}

func (s *Store) claim(ctx context.Context, worker string, lease time.Duration, queue string) (Job, error) {
	if worker == "" || lease <= 0 {
		return Job{}, errors.New("worker identity and positive lease required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO workers(id,last_heartbeat_at) VALUES($1,now()) ON CONFLICT(id) DO UPDATE SET last_heartbeat_at=now()`, worker); err != nil {
		return Job{}, err
	}
	var j Job
	err = tx.QueryRow(ctx, `SELECT j.id::text,j.queue_id,j.task_type,j.payload,j.status,j.priority,j.attempts,j.max_attempts,j.run_at,j.created_at,j.generation FROM jobs j JOIN queues q ON q.id=j.queue_id WHERE q.paused=false AND ($1::text IS NULL OR q.id=$1) AND j.attempts<j.max_attempts AND j.status IN ('pending','scheduled','retry_wait') AND j.run_at<=now() ORDER BY j.priority DESC,j.run_at,j.created_at LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, nilIfEmpty(queue)).Scan(&j.ID, &j.Queue, &j.TaskType, &j.Payload, &j.Status, &j.Priority, &j.Attempts, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, pgx.ErrNoRows
	}
	if err != nil {
		return Job{}, err
	}
	j.Attempts++
	j.Generation++
	j.Status = "running"
	err = tx.QueryRow(ctx, `UPDATE jobs SET status='running',attempts=$2,generation=$3,worker_id=$4,lease_expires_at=now()+$5::interval,started_at=COALESCE(started_at,now()),updated_at=now() WHERE id=$1 RETURNING worker_id`, j.ID, j.Attempts, j.Generation, worker, fmt.Sprintf("%f seconds", lease.Seconds())).Scan(&j.WorkerID)
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO job_attempts(job_id,generation,worker_id,status) VALUES($1,$2,$3,'running')`, j.ID, j.Generation, worker)
	if err != nil {
		return Job{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Job{}, err
	}
	return j, nil
}

// FailAttempt atomically records an execution failure and either schedules retry or dead-letters it.
func (s *Store) FailAttempt(ctx context.Context, id, worker string, generation int64, summary string, retryable bool, retryAt time.Time) error {
	summary = sanitizeFailure(summary)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var attempts, maxAttempts int
	err = tx.QueryRow(ctx, `SELECT j.attempts,j.max_attempts FROM jobs j JOIN job_attempts a ON a.job_id=j.id AND a.generation=j.generation WHERE j.id=$1 AND j.worker_id=$2 AND j.generation=$3 AND j.status='running' AND j.lease_expires_at>now() AND a.worker_id=$2 AND a.status='running' FOR UPDATE OF j,a`, id, worker, generation).Scan(&attempts, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	retrying := retryable && attempts < maxAttempts
	jobStatus, attemptStatus := "dead_lettered", "dead_lettered"
	transition := job.DeadLetter
	if retrying {
		jobStatus, attemptStatus = "retry_wait", "retry_wait"
		transition = job.RetryWait
	}
	lifecycle := job.Job{Status: job.Running}
	if err := lifecycle.Transition(transition, time.Now()); err != nil {
		return err
	}
	if retrying {
		var future bool
		if retryAt.IsZero() {
			return errors.New("retry time must be in the future")
		}
		if err = tx.QueryRow(ctx, `SELECT $1::timestamptz>now()`, retryAt.UTC()).Scan(&future); err != nil {
			return err
		}
		if !future {
			return errors.New("retry time must be in the future")
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE jobs SET status=$4,run_at=CASE WHEN $4='retry_wait' THEN $5 ELSE run_at END,worker_id=NULL,lease_expires_at=NULL,error_summary=$6,completed_at=CASE WHEN $4='dead_lettered' THEN now() ELSE NULL END,updated_at=now() WHERE id=$1 AND worker_id=$2 AND generation=$3 AND status='running' AND lease_expires_at>now()`, id, worker, generation, jobStatus, retryAt.UTC(), summary)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	tag, err = tx.Exec(ctx, `UPDATE job_attempts SET status=$4,error_summary=$5,finished_at=now() WHERE job_id=$1 AND generation=$2 AND worker_id=$3 AND status='running'`, id, generation, worker, attemptStatus, summary)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// RecoverExpired finalizes at most limit expired executions. Row locks serialize competing recovery workers.
func (s *Store) RecoverExpired(ctx context.Context, limit int, queue string, retryBase, retryMax time.Duration) (int, error) {
	if limit < 1 || retryBase <= 0 || retryMax < retryBase {
		return 0, errors.New("invalid lease recovery configuration")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT j.id::text,j.worker_id,j.generation,j.attempts,j.max_attempts FROM jobs j WHERE j.status='running' AND ($2::text IS NULL OR j.queue_id=$2) AND j.lease_expires_at<=now() ORDER BY j.lease_expires_at,j.id LIMIT $1 FOR UPDATE OF j SKIP LOCKED`, limit, nilIfEmpty(queue))
	if err != nil {
		return 0, err
	}
	type expired struct {
		id, worker    string
		generation    int64
		attempts, max int
	}
	var found []expired
	for rows.Next() {
		var item expired
		if err = rows.Scan(&item.id, &item.worker, &item.generation, &item.attempts, &item.max); err != nil {
			rows.Close()
			return 0, err
		}
		found = append(found, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, item := range found {
		status := job.DeadLetter
		attemptStatus := "dead_lettered"
		var retryDelay any
		if item.attempts < item.max {
			status = job.RetryWait
			attemptStatus = "retry_wait"
			retryDelay = fmt.Sprintf("%f seconds", job.RetryDelay(retryBase, retryMax, item.attempts).Seconds())
		}
		lifecycle := job.Job{Status: job.Running}
		if err = lifecycle.Transition(status, time.Now()); err != nil {
			return 0, err
		}
		summary := "worker lease expired; execution outcome unknown"
		tag, e := tx.Exec(ctx, `UPDATE job_attempts SET status=$4,error_summary=$5,finished_at=now() WHERE job_id=$1 AND generation=$2 AND worker_id=$3 AND status='running'`, item.id, item.generation, item.worker, attemptStatus, summary)
		if e != nil {
			return 0, e
		}
		if tag.RowsAffected() != 1 {
			return 0, fmt.Errorf("expired job %s has no matching running attempt", item.id)
		}
		tag, e = tx.Exec(ctx, `UPDATE jobs SET status=$4,run_at=CASE WHEN $4='retry_wait' THEN now()+$5::interval ELSE run_at END,worker_id=NULL,lease_expires_at=NULL,error_summary=$6,completed_at=CASE WHEN $4='dead_lettered' THEN now() ELSE NULL END,updated_at=now() WHERE id=$1 AND generation=$2 AND worker_id=$3 AND status='running' AND lease_expires_at<=now()`, item.id, item.generation, item.worker, status, retryDelay, summary)
		if e != nil {
			return 0, e
		}
		if tag.RowsAffected() != 1 {
			return 0, fmt.Errorf("expired job %s changed during recovery", item.id)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(found), nil
}

func sanitizeFailure(s string) string {
	const max = 1000
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r != 0x7f {
			if b.Len()+len(string(r)) > max {
				break
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Store) RenewLease(ctx context.Context, id, worker string, generation int64, lease time.Duration) error {
	if lease <= 0 {
		return errors.New("lease duration must be positive")
	}
	tag, err := s.pool.Exec(ctx, `UPDATE jobs SET lease_expires_at=now()+$4::interval,updated_at=now() WHERE id=$1 AND worker_id=$2 AND generation=$3 AND status='running' AND lease_expires_at>now()`, id, worker, generation, fmt.Sprintf("%f seconds", lease.Seconds()))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Complete(ctx context.Context, id, worker string, generation int64, result json.RawMessage) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var attemptWorker, attemptStatus string
	err = tx.QueryRow(ctx, `SELECT a.worker_id,a.status FROM job_attempts a JOIN jobs j ON j.id=a.job_id WHERE a.job_id=$1 AND a.generation=$2 AND j.worker_id=$3 AND j.generation=$2 AND j.status='running' AND j.lease_expires_at>now() FOR UPDATE OF j,a`, id, generation, worker).Scan(&attemptWorker, &attemptStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if attemptWorker != worker || attemptStatus != "running" {
		return ErrNotFound
	}
	tag, err := tx.Exec(ctx, `UPDATE jobs SET status='completed',result=$4,worker_id=NULL,lease_expires_at=NULL,completed_at=now(),updated_at=now() WHERE id=$1 AND worker_id=$2 AND generation=$3 AND status='running' AND lease_expires_at>now()`, id, worker, generation, result)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	tag, err = tx.Exec(ctx, `UPDATE job_attempts SET status='completed',finished_at=now(),result=$3 WHERE job_id=$1 AND generation=$2 AND worker_id=$4 AND status='running'`, id, generation, result, worker)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}
