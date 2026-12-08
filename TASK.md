# GoQueue Task Ledger

Updated: 2026-12-08. Evidence reconciled to `main` commit `0d30e7329f2be6b655f673a575be9c9ca825402c` and GitHub Actions run 47994206070.

## Implemented and verified
- Foundation documentation, initial Goose migration, pgx-backed store, authenticated REST API, and bounded in-memory worker pool committed in `b659a245cb3bfba373f8a44b3a5cbf1bf47555d6`.
- GitHub Actions run [47991675742](https://github.com/0xyz-exe/goqueue/actions/runs/47991675742) completed successfully on Ubuntu 26.04 with Go 1.27.4 and PostgreSQL 17.6. Goose migration succeeded; `gofmt`, `go vet`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go build ./...` passed.
- PostgreSQL integration tests run on that checkpoint: `TestCompleteIsAtomicAndFenced` and `TestCompleteRollsBackIfAttemptIsMissing`; both passed against the CI database. CI race run also exercised database-gated tests.
- Local Go 1.27.4 checks after added tests: `go test -count=1 -v ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, `git diff --check` passed. Five PostgreSQL tests skipped locally because `GOQUEUE_TEST_DATABASE_URL` is unset.
- Repository `https://github.com/0xyz-exe/goqueue` is public, owned by `0xyz-exe`; remote main matches the checkpoint SHA. No release created.

## Newly implemented and verified (commit `76887f2085e1f618f70f03cc15f36ac096cfaad9`)
- Added canonical-payload idempotency/conflict coverage, concurrent same-key submission coverage, and concurrent unique-claim coverage against PostgreSQL. GitHub Actions run [47993374225](https://github.com/0xyz-exe/goqueue/actions/runs/47993374225) passed on Ubuntu 26.04 / Go 1.27.4 / PostgreSQL 17.6. Verbose integration logs show all five store tests passed; quality and PostgreSQL-backed race jobs passed.
- CI is split into `quality`, `postgres-integration`, and `race` jobs; integration tests fail if their required database DSN is missing. CI uses a disposable password-protected PostgreSQL service.
- Local suite remains green; five PostgreSQL-gated tests skipped locally due to absent local DSN.
- Current `main` additionally excludes exhausted jobs from claim selection. CI run [47994206070](https://github.com/0xyz-exe/goqueue/actions/runs/47994206070) passed on exact code commit `0d30e7329f2be6b655f673a575be9c9ca825402c`; the new maximum-attempt regression and all five PostgreSQL store tests passed, as did quality and PostgreSQL-backed race jobs. The following ledger-only commit documents this result.

## Critical incomplete / unverified requirements
- M1 incomplete: database-backed claim is transactionally written using `FOR UPDATE SKIP LOCKED`, but claim correctness beyond unique concurrent claim, expired-lease semantics, idempotency collision handling, and delayed/paused eligibility lack sufficient verified coverage. Claim query now excludes jobs whose attempt count has reached maximum; the exact-head PostgreSQL-gated regression passed. Remaining M1 criteria are not established by the current evidence.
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
