# GoQueue

GoQueue is an experimental self-hosted PostgreSQL-backed job queue and scheduler written in Go.

> **Active development — not production-ready.** Goose migration and the existing PostgreSQL completion/rollback tests passed in GitHub Actions on the initial checkpoint. Additional claim and idempotency integration coverage is being added; those cases are not verified yet. The in-memory worker pool is not connected to durable execution. See [TASK.md](TASK.md).

## Implemented locally

- Versioned REST API with bearer-key protection, strict JSON decoding, and bounded request body.
- pgx-backed PostgreSQL store, Goose migration, and queue/job submission, listing, cancellation, pause/resume, claim, and completion code.
- Transactional job/attempt completion with ownership, generation, status, and lease checks.
- Bounded in-memory handler pool with panic recovery, timeouts, cooperative cancellation, and drain; not a durable worker runtime.
- Job lifecycle validation and overflow-safe capped exponential retry calculation.

Implemented code has not all been verified against real PostgreSQL. Run `go test ./...` for unit tests; PostgreSQL integration tests require `GOQUEUE_TEST_DATABASE_URL`.

## Planned architecture

PostgreSQL is the durable source of truth. Workers will claim eligible rows in short transactions using `FOR UPDATE SKIP LOCKED`, persist an owner and monotonically increasing generation, then execute outside the transaction. Completion must condition on the current owner/generation. Delivery is at least once: a crash after an external side effect and before completion can cause a repeat. Handlers must be idempotent for external effects.

## License

MIT; see [LICENSE](LICENSE).
