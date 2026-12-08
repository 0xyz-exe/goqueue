package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/0xyz-exe/goqueue/internal/store/postgres"
	"github.com/0xyz-exe/goqueue/internal/worker"
)

func runWorker(parent context.Context, args []string) error {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	id := fs.String("id", "", "unique worker process identity")
	queue := fs.String("queue", "", "queue name (empty means all queues)")
	concurrency := fs.Int("concurrency", 4, "maximum active executions")
	lease := fs.Duration("lease", 30*time.Second, "execution lease duration")
	renew := fs.Duration("renew-every", 10*time.Second, "lease renewal interval")
	poll := fs.Duration("poll", 250*time.Millisecond, "idle poll interval")
	pollMax := fs.Duration("poll-max", 5*time.Second, "maximum poll backoff")
	timeout := fs.Duration("timeout", 5*time.Minute, "execution timeout")
	grace := fs.Duration("shutdown-grace", 30*time.Second, "shutdown drain period")
	retryBase := fs.Duration("retry-base", time.Second, "base retry delay")
	retryMax := fs.Duration("retry-max", 5*time.Minute, "maximum retry delay")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" {
		return fmt.Errorf("--id is required")
	}
	cfg := worker.Config{ID: *id, Queue: *queue, Concurrency: *concurrency, Lease: *lease, RenewEvery: *renew, Poll: *poll, PollMax: *pollMax, Timeout: *timeout, ShutdownGrace: *grace, RetryBase: *retryBase, RetryMax: *retryMax, Logger: slog.New(slog.NewJSONHandler(os.Stderr, nil))}
	reg := worker.NewRegistry()
	if err := reg.Register("json.transform", worker.HandlerFunc(func(_ context.Context, p []byte) error {
		if !json.Valid(p) {
			return worker.PermanentError{Err: fmt.Errorf("invalid JSON payload")}
		}
		return nil
	})); err != nil {
		return err
	}
	store, err := postgres.Open(parent, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer store.Close()
	runtime, err := worker.NewDurable(store, reg, cfg)
	if err != nil {
		return err
	}
	return runtime.Run(parent)
}
