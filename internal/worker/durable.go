package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/0xyz-exe/goqueue/internal/job"
	"github.com/0xyz-exe/goqueue/internal/store/postgres"
	"github.com/jackc/pgx/v5"
)

type DurableStore interface {
	Claim(context.Context, string, time.Duration) (postgres.Job, error)
	ClaimQueue(context.Context, string, time.Duration, string) (postgres.Job, error)
	Complete(context.Context, string, string, int64, json.RawMessage) error
	FailAttempt(context.Context, string, string, int64, string, bool, time.Time) error
	RenewLease(context.Context, string, string, int64, time.Duration) error
	RecoverExpired(context.Context, int, string, time.Duration, time.Duration) (int, error)
}

type Config struct {
	ID            string
	Queue         string
	Concurrency   int
	Lease         time.Duration
	RenewEvery    time.Duration
	Poll          time.Duration
	PollMax       time.Duration
	Timeout       time.Duration
	RetryBase     time.Duration
	RetryMax      time.Duration
	ShutdownGrace time.Duration
	Logger        *slog.Logger
	RecoverEvery  time.Duration
	RecoverBatch  int
}

type Durable struct {
	store    DurableStore
	registry *Registry
	cfg      Config
	mu       sync.Mutex
	started  bool
}

func NewDurable(store DurableStore, registry *Registry, cfg Config) (*Durable, error) {
	if store == nil || registry == nil || cfg.ID == "" || cfg.Concurrency < 1 || cfg.Lease <= 0 || cfg.RenewEvery <= 0 || cfg.RenewEvery >= cfg.Lease || cfg.Poll <= 0 || cfg.PollMax < cfg.Poll || cfg.Timeout <= 0 || cfg.ShutdownGrace <= 0 || cfg.RetryBase <= 0 || cfg.RetryMax < cfg.RetryBase {
		return nil, errors.New("invalid durable worker configuration")
	}
	if cfg.RecoverEvery <= 0 {
		cfg.RecoverEvery = cfg.Poll
	}
	if cfg.RecoverBatch <= 0 {
		cfg.RecoverBatch = cfg.Concurrency
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Durable{store: store, registry: registry, cfg: cfg}, nil
}

func (d *Durable) Run(ctx context.Context) error {
	d.mu.Lock()
	if d.started {
		d.mu.Unlock()
		return ErrPoolStarted
	}
	d.started = true
	d.mu.Unlock()
	claimCtx, stopClaims := context.WithCancel(context.Background())
	execCtx, cancelExecutions := context.WithCancel(context.Background())
	stopWatcher := make(chan struct{})
	defer close(stopWatcher)
	go func() {
		select {
		case <-ctx.Done():
			stopClaims()
		case <-stopWatcher:
		}
	}()
	var wg sync.WaitGroup
	for range d.cfg.Concurrency {
		wg.Add(1)
		go func() { defer wg.Done(); d.consume(claimCtx, execCtx) }()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		stopClaims()
		grace, cancel := context.WithTimeout(context.Background(), d.cfg.ShutdownGrace)
		defer cancel()
		select {
		case <-done:
			cancelExecutions()
			return nil
		case <-grace.Done():
			cancelExecutions()
			return grace.Err()
		}
	case <-done:
		stopClaims()
		cancelExecutions()
		return nil
	}
}

func (d *Durable) consume(claimCtx, execCtx context.Context) {
	backoff := d.cfg.Poll
	lastRecovery := time.Time{}
	for claimCtx.Err() == nil {
		if lastRecovery.IsZero() || time.Since(lastRecovery) >= d.cfg.RecoverEvery {
			recoverCtx, stop := context.WithTimeout(claimCtx, d.cfg.Lease)
			n, err := d.store.RecoverExpired(recoverCtx, d.cfg.RecoverBatch, d.cfg.Queue, d.cfg.RetryBase, d.cfg.RetryMax)
			stop()
			lastRecovery = time.Now()
			if err != nil {
				d.cfg.Logger.Warn("expired lease recovery failed", "worker_id", d.cfg.ID, "queue_id", d.cfg.Queue, "error", sanitizeLog(err.Error()))
			} else if n > 0 {
				d.cfg.Logger.Warn("expired executions recovered", "worker_id", d.cfg.ID, "queue_id", d.cfg.Queue, "count", n)
			}
		}
		if claimCtx.Err() != nil {
			return
		}
		var j postgres.Job
		var err error
		if d.cfg.Queue == "" {
			j, err = d.store.Claim(claimCtx, d.cfg.ID, d.cfg.Lease)
		} else {
			j, err = d.store.ClaimQueue(claimCtx, d.cfg.ID, d.cfg.Lease, d.cfg.Queue)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			sleep(claimCtx, backoff)
			backoff = min(backoff*2, d.cfg.PollMax)
			continue
		}
		if err != nil {
			d.cfg.Logger.Error("queue claim failed", "worker_id", d.cfg.ID, "error", sanitizeLog(err.Error()))
			sleep(claimCtx, jitter(backoff))
			backoff = min(backoff*2, d.cfg.PollMax)
			continue
		}
		backoff = d.cfg.Poll
		d.execute(execCtx, j)
	}
}

func (d *Durable) execute(parent context.Context, j postgres.Job) {
	ctx, cancel := context.WithTimeout(parent, d.cfg.Timeout)
	leaseDone := make(chan struct{})
	leaseStop := make(chan struct{})
	lost := make(chan struct{})
	go func() {
		defer close(leaseDone)
		t := time.NewTicker(d.cfg.RenewEvery)
		defer t.Stop()
		for {
			select {
			case <-leaseStop:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				renewCtx, stop := context.WithTimeout(context.Background(), d.cfg.RenewEvery)
				err := d.store.RenewLease(renewCtx, j.ID, d.cfg.ID, j.Generation, d.cfg.Lease)
				stop()
				if err != nil {
					d.cfg.Logger.Warn("lease renewal failed; cancelling execution", "job_id", j.ID, "worker_id", d.cfg.ID, "generation", j.Generation, "error", sanitizeLog(err.Error()))
					close(lost)
					cancel()
					return
				}
			}
		}
	}()
	h, ok := d.registry.get(j.TaskType)
	var handlerErr error
	if !ok {
		handlerErr = PermanentError{Err: fmt.Errorf("unknown task type %q", j.TaskType)}
	} else {
		func() {
			defer func() {
				if recover() != nil {
					handlerErr = PermanentError{Err: errors.New("handler panic (details withheld)")}
				}
			}()
			handlerErr = h.Handle(ctx, j.Payload)
		}()
	}
	// Keep lease renewal active through durable outcome persistence.
	defer func() { close(leaseStop); cancel(); <-leaseDone }()
	select {
	case <-lost:
		return
	default:
	}
	if handlerErr == nil && ctx.Err() != nil {
		handlerErr = ctx.Err()
	}
	persistCtx, persistCancel := context.WithTimeout(context.Background(), d.cfg.Lease)
	defer persistCancel()
	if handlerErr == nil {
		if err := d.store.Complete(persistCtx, j.ID, d.cfg.ID, j.Generation, json.RawMessage(`null`)); err != nil {
			d.cfg.Logger.Error("completion persistence failed", "job_id", j.ID, "worker_id", d.cfg.ID, "generation", j.Generation, "error", sanitizeLog(err.Error()))
		}
		return
	}
	if errors.Is(handlerErr, context.Canceled) && parent.Err() != nil {
		return
	}
	retryable := errors.Is(handlerErr, context.DeadlineExceeded)
	var re RetryableError
	if errors.As(handlerErr, &re) {
		retryable = true
	}
	retryAt := time.Time{}
	if retryable && j.Attempts < j.MaxAttempts {
		retryAt = time.Now().UTC().Add(jitter(retryDelay(d.cfg.RetryBase, d.cfg.RetryMax, j.Attempts)))
	}
	if err := d.store.FailAttempt(persistCtx, j.ID, d.cfg.ID, j.Generation, handlerErr.Error(), retryable, retryAt); err != nil {
		d.cfg.Logger.Error("failure persistence failed", "job_id", j.ID, "worker_id", d.cfg.ID, "generation", j.Generation, "error", sanitizeLog(err.Error()))
	}
}

func retryDelay(base, maximum time.Duration, attempt int) time.Duration {
	return job.RetryDelay(base, maximum, attempt)
}
func jitter(d time.Duration) time.Duration {
	if d <= 1 {
		return d
	}
	return d/2 + time.Duration(rand.Int64N(int64(d-d/2)))
}
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
func sanitizeLog(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
