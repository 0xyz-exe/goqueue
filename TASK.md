# GoQueue Task Ledger

Updated: 2026-12-08. Published code evidence through `main` commit `59cd707f181166fdbc720c26a96411b117aeba81`, CI run 47996583225. This ledger update is documentation-only and will have a separate CI run.

## Implemented and verified
- Foundation documentation, initial Goose migration, pgx-backed store, authenticated REST API, and bounded in-memory worker pool committed in `b659a245cb3bfba373f8a44b3a5cbf1bf47555d6`.
- GitHub Actions run [47991675742](https://github.com/0xyz-exe/goqueue/actions/runs/47991675742) completed successfully on Ubuntu 26.04 with Go 1.27.4 and PostgreSQL 17.6. Goose migration succeeded; `gofmt`, `go vet`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go build ./...` passed.
- PostgreSQL integration tests run on that checkpoint: `TestCompleteIsAtomicAndFenced` and `TestCompleteRollsBackIfAttemptIsMissing`; both passed against the CI database. CI race run also exercised database-gated tests.
- Local Go 1.27.4 checks after added tests: `go test -count=1 -v ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, `git diff --check` passed. Five PostgreSQL tests skipped locally because `GOQUEUE_TEST_DATABASE_URL` is unset.
- Repository `https://github.com/0xyz-exe/goqueue` is public, owned by `0xyz-exe`; remote main matches the checkpoint SHA. No release created.

## Newly implemented and verified (commit `76887f2085e1f618f70f03cc15f36ac096cfaad9`)
- Added canonical-payload idempotency/conflict coverage, concurrent same-key submission coverage, and concurrent unique-claim coverage against PostgreSQL. GitHub Actions run [47993374225](https://github.com/0xyz-exe/goqueue/actions/runs/47993374225) passed on Ubuntu 26.04 / Go 1.27.4 / PostgreSQL 17.6. Verbose integration logs show all five store tests present at that commit passed; quality and PostgreSQL-backed race jobs passed.
- CI is split into `quality`, `postgres-integration`, and `race` jobs; integration tests fail if their required database DSN is missing. CI uses a disposable password-protected PostgreSQL service.
- Local suite remains green; five PostgreSQL-gated tests skipped locally due to absent local DSN.
- Current `main` additionally excludes exhausted jobs from claim selection. CI run [47994206070](https://github.com/0xyz-exe/goqueue/actions/runs/47994206070) passed on exact code commit `0d30e7329f2be6b655f673a575be9c9ca825402c`; the new maximum-attempt regression and all five PostgreSQL store tests passed, as did quality and PostgreSQL-backed race jobs. The following ledger-only commit documents this result.

## Additional verified M1 evidence (commit `ad8e085b9993c44cd342df5c4fd9f54380cfb598`)
- Added PostgreSQL integration test proving future-scheduled jobs are not claimed early and paused queues suppress dispatch until resumed. Run [47995778989](https://github.com/0xyz-exe/goqueue/actions/runs/47995778989) passed all three CI jobs; verbose PostgreSQL logs show `TestClaimRespectsScheduleAndQueuePause` passed alongside the other store integration tests. Race job passed.

## Latest local implementation (not yet PostgreSQL-CI verified)
- `internal/store/postgres/store.go` adds `FailAttempt`, atomically finalizing the currently owned running attempt as retry_wait or dead_lettered, scheduling the retry time, clearing lease ownership, recording a sanitized bounded error summary, and enforcing attempt exhaustion.
- `TestFailAttemptPersistsRetryAndDeadLettersExhaustion` covers durable retry timestamp/ineligibility, second attempt, exhaustion to dead-letter, sanitized failure history, and no additional claim. Local tests pass, but PostgreSQL-gated behavior is skipped without `GOQUEUE_TEST_DATABASE_URL`; requires GitHub Actions validation before claiming verified.
- This remains a store-level primitive, not an end-to-end worker pipeline. No DLQ replay, lease recovery service, integrated worker loop, or process-level proof yet.

## Critical incomplete / unverified requirements
- M1 incomplete: existing integration evidence covers durable inserts used by tests, canonical payload dedupe/conflict, unique concurrent claims, max-attempt filtering, schedule eligibility, paused/resumed queues, completion fencing, and rollback. Still unverified: persistence across store/process restart; full API-to-database behavior and authorization boundary coverage; database failure/transaction rollback on submit; maximum boundary behavior under lease expiry; broader DB constraints and migration-upgrade/recovery. M1 acceptance remains unmet.
- M2 incomplete: pool remains in-memory/disconnected and discards handler errors; durable outcomes, retry execution, dead-letter handling, expired-lease recovery, durable worker loop, and process recovery are missing. A store-level ownership/generation/expiry-guarded `RenewLease` operation now exists and is PostgreSQL integration-verified, but no production runtime invokes it.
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
