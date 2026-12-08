# GoQueue Task Ledger

Updated: 2026-12-08. Evidence reconciled to published commit `76887f2085e1f618f70f03cc15f36ac096cfaad9` and GitHub Actions run 47993374225.

## Implemented and verified
- Foundation documentation, initial Goose migration, pgx-backed store, authenticated REST API, and bounded in-memory worker pool committed in `b659a245cb3bfba373f8a44b3a5cbf1bf47555d6`.
- GitHub Actions run [47991675742](https://github.com/0xyz-exe/goqueue/actions/runs/47991675742) completed successfully on Ubuntu 26.04 with Go 1.27.4 and PostgreSQL 17.6. Goose migration succeeded; `gofmt`, `go vet`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go build ./...` passed.
- PostgreSQL integration tests run on that checkpoint: `TestCompleteIsAtomicAndFenced` and `TestCompleteRollsBackIfAttemptIsMissing`; both passed against the CI database. CI race run also exercised database-gated tests.
- Local Go 1.27.4 checks after added tests: `go test -count=1 -v ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, `git diff --check` passed. Four PostgreSQL tests skipped locally because `GOQUEUE_TEST_DATABASE_URL` is unset.
- Repository `https://github.com/0xyz-exe/goqueue` is public, owned by `0xyz-exe`; remote main matches the checkpoint SHA. No release created.

## Implemented, pending exact-head verification
- Added PostgreSQL integration tests for canonical payload idempotency/conflict and concurrent unique claims. Added separated quality, PostgreSQL integration, and PostgreSQL-enabled Linux race CI jobs. These uncommitted changes require a fresh CI run; do not treat as verified.

## Critical incomplete / unverified requirements
- M1 incomplete: database-backed claim is transactionally written using `FOR UPDATE SKIP LOCKED`, but claim correctness, max-attempt filtering, expired-lease semantics, idempotency collision handling, and delayed/paused eligibility lack sufficient verified coverage. Existing initial CI does not establish all M1 criteria.
- M2 incomplete: pool is in-memory, disconnected from PostgreSQL; it discards handler errors and has no durable result path, lease renewal, retry execution, maximum-attempt policy, dead-letter transition, expired-lease recovery, or process-level recovery.
- Cancellation applies only to pending/scheduled/retry jobs; API uses one shared bearer key, without scoped key management/rate limiting.
- Security jobs (`govulncheck`, secret scanning) not configured. Docker verification, scheduler, workflows, dashboard/SSE, SDK/CLI/OpenAPI, Playwright, coverage, benchmarks, and screenshots not implemented/verified.

## Repository and publication
- Branch `main`, clean at inspected checkpoint before current uncommitted CI/test/docs edits; initial commit `b659a245cb3bfba373f8a44b3a5cbf1bf47555d6`.
- GitHub identity verified as `0xyz-exe`; public repository metadata/topics set. No force-push, release, or homepage.
- Next: verify this worktree diff and secrets; commit the scoped integration/CI/docs changes; push; inspect new exact-SHA CI results. Continue durable worker only after current changes are checkpointed and validated.

## Local environment
- Windows local Go tests/vet/build/module verification work. Local PostgreSQL unavailable; do not repeat diagnostics. Local PostgreSQL tests therefore skip. Linux GitHub CI supports CGO/race testing.

## Deferred roadmap
M3 scheduler; M4 DAG workflows; M5 operational dashboard/SSE; M6 SDK/CLI/OpenAPI/Compose/runbooks; M7 security, reliability, E2E, performance; M8 screenshots and release assessment. Project remains experimental and not production-ready.
