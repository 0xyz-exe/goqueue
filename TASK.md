# GoQueue Task Ledger

Updated: 2026-12-08. Published code evidence through `main` commit `100f549618e5c63137b026f273c7543fd5840334`, CI run [48002718756](https://github.com/0xyz-exe/goqueue/actions/runs/48002718756). This ledger update will trigger a documentation-only CI run.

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

## Verified failure-finalization slice (commit `36094b972f728fc68505eef7f944c6e37ef0bcc5`)
- Added `FailAttempt` to atomically finalize a currently owned running job and matching attempt as retry_wait or dead_lettered; persists retry eligibility and bounded control-character-stripped failure summary; enforces max-attempt exhaustion.
- PostgreSQL integration `TestFailAttemptPersistsRetryAndDeadLettersExhaustion` verifies persisted retry timestamp, premature-claim rejection, second attempt, exhaustion to dead-letter, sanitized attempt history, and no further claim. Exact-head CI run [47998229895](https://github.com/0xyz-exe/goqueue/actions/runs/47998229895) passed quality, PostgreSQL migration/integration, and race jobs.
- Store-level primitive only—not wired to handlers/runtime. No DLQ replay, lease recovery service, integrated worker loop, or process-level proof yet.

## New durable runtime (local checks passed; DB integration CI pending)
- Added `goqueue worker` with configured identity, optional queue, fixed concurrency, polling/backoff, timeout, lease heartbeat and grace flags; `NewDurable` validates config.
- Added bounded durable runtime, explicit retryable/permanent error types, handler panic containment without persisting panic details, outcome persistence and cooperative context cancellation. Claim capacity is bounded by worker goroutine count; no prefetch.
- Added queue-filtered transactional claim API, deterministic handler-outcome/lease-renewal tests, and a real PostgreSQL worker-runtime success test. CI integration job now includes `./internal/worker`; its exact-head validation is pending.
- Graceful drain separates claim cancellation from execution context; non-cooperative handler can still prevent timely join after grace because Go cannot kill goroutines. Lease loss cancels handler; completion/failure are fenced. Retry timing currently uses bounded jitter around existing exponential delay; the retry execution decision persists to DB.
- This is an initial execution slice, not M2 completion. Recovery, DLQ replay, process-level reliability, robust interruption-to-outcome finalization, real handler portfolio, and comprehensive concurrent worker/renewal testing remain.

## Critical incomplete / unverified requirements
- M1 incomplete: existing integration evidence covers durable inserts used by tests, canonical payload dedupe/conflict, unique concurrent claims, max-attempt filtering, schedule eligibility, paused/resumed queues, completion fencing, and rollback. Still unverified: persistence across store/process restart; full API-to-database behavior and authorization boundary coverage; database failure/transaction rollback on submit; maximum boundary behavior under lease expiry; broader DB constraints and migration-upgrade/recovery. M1 acceptance remains unmet.
- M2 incomplete: new PostgreSQL-backed worker loop, persisted outcomes, retries, and runtime lease renewal are implemented locally; exact-head CI/runtime integration remains pending. Expired-lease finalization/recovery, DLQ replay, process crash recovery, robust bounded shutdown for non-cooperative handlers, and broad multi-worker race scenarios remain unimplemented/unverified. `internal/worker` in-memory Pool remains a separate API and still discards errors; the new durable runtime does not use it.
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
