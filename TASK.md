# GoQueue Task Ledger

Historical checkpoint (2026-12-08). Then-published HEAD `8d9539879fbe95f1d899562c4d38a74c639d99f0`; exact-head CI [48048736444](https://github.com/0xyz-exe/goqueue/actions/runs/48048736444) passed PostgreSQL integration and Linux race but failed quality because govulncheck v1.1.4 panicked under Go 1.27.4 (`unexpected expr: *ast.KeyValueExpr`). Replaced with pinned govulncheck v1.10.0; module metadata confirms upstream tag, `GoVersion: 1.26.0`; Windows/Go 1.27.4 source scan completed with `No vulnerabilities found.` Isolated required vulnerability and secret scans into independent CI jobs. Gitleaks v8.30.1 full-history local scan first caught a reviewed generic-api-key false positive in historical README security-policy wording; `.gitleaks.toml` narrowly allows only that commit/path and redacted rescan reported `no leaks found`. Local Go 1.27.4 tests, vet, module verification, and build pass. New CI verification pending. M0–M2 remain incomplete.

## Security patch increment (2026-12-11)

- [CI #48799371125](https://github.com/0xyz-exe/goqueue/actions/runs/48799371125) passed quality, PostgreSQL integration, race and secret scan but failed govulncheck on three standard-library advisories; [dashboard E2E #48799371148](https://github.com/0xyz-exe/goqueue/actions/runs/48799371148) passed.
- Bump Go to 1.27.5, the fixed patch named in the scanner output. No suppression; exact-head verification pending.

## Latest recorded verification (2026-12-11)

- Reviewed main baseline `a81ddc429ed5c1b9158c65e1716b4cf07bcbafcb`: [CI #48466643248](https://github.com/0xyz-exe/goqueue/actions/runs/48466643248) and [dashboard E2E #48466643417](https://github.com/0xyz-exe/goqueue/actions/runs/48466643417) passed. Five verified original screenshot files from the latter are included in the README gallery.
- Prior checkpoints below are historical; no release or production acceptance is claimed.

## Dashboard slice — historical development notes
- Added PostgreSQL-backed aggregate counts for queues, job states, and worker heartbeats; authenticated Go HTML overview; responsive dark/light styling; signed HttpOnly SameSite session cookie; bounded login request; regression tests; Playwright browser suite; hosted PostgreSQL E2E and screenshot-artifact workflow with sanitized synthetic fixtures.
- Local checks passed: `go fmt ./...`, `go test -count=1 ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, `git diff --check`, `npm ci`, `npm audit`, Playwright test discovery, and `actionlint` on both workflows. PostgreSQL integration and actual browser execution await hosted Actions.
- Dashboard supports overview only; no job submission/detail/attempt, DLQ, or worker browsing UI. Screenshots/README embeds and remote publication still pending. Do not claim delivery complete.
- Workflow currently runs on push, pull request, and manual dispatch; screenshot artifact uses pinned upload-artifact v4.6.2. Demo DB credentials are isolated synthetic CI-only values, not secrets.

## Historical published baseline
- At that checkpoint, remote `main` was `54bb7353a6b6b59ff6c7d3ea3e124e245673e961`; last verified exact-head CI run [48052507488](https://github.com/0xyz-exe/goqueue/actions/runs/48052507488) passed all five jobs. Dashboard work is not yet committed or verified remotely.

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
- At this checkpoint, failure finalization was store-level; the later durable runtime is verified at commit `100f549618e5c63137b026f273c7543fd5840334`. DLQ replay and process-level proof remain pending.

## Durable runtime and lease recovery
- Durable runtime verified at code commit `100f549618e5c63137b026f273c7543fd5840334`, CI run [48002718756](https://github.com/0xyz-exe/goqueue/actions/runs/48002718756): PostgreSQL-backed success execution, worker lease renewal, bounded claim concurrency, handler outcomes, CI quality and race.
- Added `RecoverExpired`: bounded `FOR UPDATE SKIP LOCKED`, attempt-history validation/finalization, attempt-budget enforcement, retry/dead-letter transitions. Claim no longer directly reclaims expired running rows; recovery establishes the next state/generation path. Runtime periodically invokes recovery.
- Exact-head CI [48011818804](https://github.com/0xyz-exe/goqueue/actions/runs/48011818804) passed on `8cca58fe907d3cb976ed29acdf6f7eee842a7123`: migrations, PostgreSQL integration tests (including final-attempt dead-letter, retry eligibility, competing recoverers, stale completion, queue-scope regression), quality, and PostgreSQL-backed race.
- Retry backoff eligibility is persisted and tested as `retry_wait` plus no-early-claim; CI test exposed and fixed a timestamp-boundary fixture error.
- Graceful drain stops claims and preserves active execution leases during its grace window. A non-cooperative handler cannot be forcibly stopped; bounded process exit and leak/recovery behavior are not verified.
- DLQ replay and subprocess crash recovery remain unimplemented. M2 remains incomplete.

## Acceptance gaps and current increment
- M1 incomplete: verified PostgreSQL evidence covers durable submissions, canonical idempotency/conflict, concurrent duplicate submission/claim, attempt-limit filtering, schedule and pause eligibility, transactional completion/fencing/rollback, retry/dead-letter outcomes, runtime success and lease renewal. Remaining: comprehensive API-to-database/auth boundaries, restart persistence proof, submit rollback, full DB constraints/migration upgrade and independent review against master criteria.
- M2 incomplete: expired lease recovery is implemented and verified by exact-head PostgreSQL CI. DLQ listing/replay, subprocess crash recovery, broad multiple-runtime concurrency, and bounded process exit with non-cooperative handlers are not implemented/verified. In-memory Pool remains distinct and still discards handler errors; durable worker does not use it.
- Cancellation applies only to pending/scheduled/retry jobs; API uses one shared bearer key, without scoped key management/rate limiting.
- Security scans are now configured but their new independent CI jobs remain unverified after the scanner failure. Local govulncheck v1.10.0 and Gitleaks v8.30.1 runs pass with the scoped historical false-positive allowlist. Docker verification, distributed scheduler, workflows, dashboard/SSE, SDK/CLI/OpenAPI, Playwright, coverage, benchmarks, and screenshots remain incomplete.

## Repository and publication
- Public repository, branch `main`, remote `origin` is `https://github.com/0xyz-exe/goqueue.git`; current code commit `8cca58fe907d3cb976ed29acdf6f7eee842a7123` is published and exact-head CI passed. No force-push or stable release.
- Next: DLQ listing/replay, subprocess crash recovery, process-bounded shutdown, security scanning, and remaining M1 acceptance. No M2/M3 completion claim until evidence gates pass.

## Local environment
- Windows local Go tests/vet/build/module verification work. Local PostgreSQL unavailable; do not repeat diagnostics. Local PostgreSQL tests therefore skip. Linux GitHub CI supports CGO/race testing.

## Deferred roadmap
M3 scheduler; M4 DAG workflows; M5 operational dashboard/SSE; M6 SDK/CLI/OpenAPI/Compose/runbooks; M7 security, reliability, E2E, performance; M8 screenshots and release assessment. Project remains experimental and not production-ready.

## CI maintenance checkpoint
- Replaced `actions/checkout@v4` and `actions/setup-go@v5` (both emitted Node.js 20 runtime warnings) with official Node.js 24 action releases, pinned to immutable commits: checkout v7.0.1 (`3d3c42e5aac5ba805825da76410c181273ba90b1`) and setup-go v7.1.0 (`d8cbb8045d7f43706b9177cceb36c1f91a6644d5`). CI verification for this workflow change is pending.
