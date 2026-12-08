package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var ErrDuplicateTask = errors.New("task type already registered")
var ErrPoolStarted = errors.New("worker pool already started")
var ErrPoolNotRunning = errors.New("worker pool is not accepting jobs")
var ErrUnknownTask = errors.New("task type is not registered")
var ErrQueueFull = errors.New("worker queue is full")

type Handler interface {
	Handle(context.Context, []byte) error
}
type HandlerFunc func(context.Context, []byte) error

func (f HandlerFunc) Handle(ctx context.Context, payload []byte) error { return f(ctx, payload) }

type RetryableError struct{ Err error }

func (e RetryableError) Error() string { return e.Err.Error() }
func (e RetryableError) Unwrap() error { return e.Err }

type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

func NewRegistry() *Registry { return &Registry{handlers: make(map[string]Handler)} }
func (r *Registry) Register(taskType string, h Handler) error {
	if taskType == "" || h == nil {
		return errors.New("task type and handler are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.handlers[taskType]; ok {
		return ErrDuplicateTask
	}
	r.handlers[taskType] = h
	return nil
}
func (r *Registry) get(taskType string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[taskType]
	return h, ok
}

type Job struct {
	TaskType string
	Payload  []byte
}
type Pool struct {
	registry    *Registry
	concurrency int
	timeout     time.Duration
	jobs        chan Job
	mu          sync.Mutex
	started     bool
	closing     bool
	wg          sync.WaitGroup
}

func NewPool(r *Registry, concurrency int, timeout time.Duration) (*Pool, error) {
	if r == nil || concurrency < 1 {
		return nil, errors.New("registry and positive concurrency required")
	}
	return &Pool{registry: r, concurrency: concurrency, timeout: timeout, jobs: make(chan Job, concurrency)}, nil
}
func (p *Pool) Start(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started {
		return ErrPoolStarted
	}
	if p.closing {
		return ErrPoolNotRunning
	}
	p.started = true
	p.wg.Add(p.concurrency)
	for i := 0; i < p.concurrency; i++ {
		go p.run(ctx)
	}
	return nil
}
func (p *Pool) Submit(ctx context.Context, j Job) error {
	if _, ok := p.registry.get(j.TaskType); !ok {
		return fmt.Errorf("%w: %s", ErrUnknownTask, j.TaskType)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started || p.closing {
		return ErrPoolNotRunning
	}
	select {
	case p.jobs <- j:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return ErrQueueFull
	}
}
func (p *Pool) Drain(ctx context.Context) error {
	p.mu.Lock()
	if p.closing {
		p.mu.Unlock()
		return ErrPoolNotRunning
	}
	if !p.started {
		p.mu.Unlock()
		return ErrPoolNotRunning
	}
	p.closing = true
	close(p.jobs)
	p.mu.Unlock()
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *Pool) run(root context.Context) {
	defer p.wg.Done()
	for j := range p.jobs {
		h, ok := p.registry.get(j.TaskType)
		if !ok {
			continue
		}
		ctx := root
		cancel := func() {}
		if p.timeout > 0 {
			ctx, cancel = context.WithTimeout(root, p.timeout)
		}
		func() { defer cancel(); defer func() { _ = recover() }(); _ = h.Handle(ctx, j.Payload) }()
	}
}
