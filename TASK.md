# GoQueue Task Ledger

Updated: 2026-12-08. Status is based on local inspection and commands in this run.

## Implemented locally; PostgreSQL behavior not verified
- M0 docs drafted: README, PRD, threat model, architecture, stack, style guide, engineering workflows, ADR, task ledger, and CI workflow. M0 is still incomplete (schema/migrations now drafted; no CI run).
- Draft M1 implementation: initial Goose migration; pgx-backed queue store; REST API with bearer key, JSON limits/strict decoding, queue create/list/pause/resume, job submit/list/get/cancel, attempts, health/readiness; serve/migrate entrypoint.
- Domain tests cover transitions/retry arithmetic; API tests cover configured/missing/wrong bearer key and unknown JSON fields.
- Go 1.27.4 runs from Hermes scratch; official archive SHA-256 verified before extraction.
- `go test -count=1 ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, and `git diff --check`: passed after current implementation.
- GitHub CLI authenticated as `0xyz-exe`.

## Critical M1/M2 limitations
- PostgreSQL unavailable locally: Docker Desktop engine absent, WSL PostgreSQL not installed, PostgreSQL binaries not found. Migration and PostgreSQL integration tests have not executed. M1 incomplete and not publishable.
- Completion/attempt writes are transactionally coupled in source; row locks validate job/attempt state, owner, generation, unexpired lease; exact affected-row checks. PostgreSQL behavior remains unverified. Gated tests cover success, stale owner, and rollback after attempt deletion.
- Claim is transactional with `FOR UPDATE SKIP LOCKED`, but expired leases can be reclaimed without max-attempt enforcement. The store does not reuse domain state transitions.
- New in-memory `internal/worker` component has explicit registry, bounded queue/concurrency, duplicate-start prevention, timeouts, panic recovery, cooperative handler context, and drain. It is not connected to PostgreSQL and is not a durable worker runtime; it discards handler errors and provides no retry or lease renewal.
- Job cancellation is pending-only. API uses one shared bearer key; no producer scopes, key hashing, or rate limiting.
- PostgreSQL-gated regression tests are compiled but skipped when `GOQUEUE_TEST_DATABASE_URL` is unset. CI workflow is drafted, not run. Native race detector remains unavailable due to CGO.
- No commits; project remains untracked. No GitHub repository created or published.

## Environment recovery
Portable official PostgreSQL distribution was not found during checks. Docker Desktop executable not found in checked locations; Docker daemon pipe is absent. WSL contains only stopped `docker-desktop` and reports WSL1 unsupported. No `postgres`/`psql` binaries, no listener on 5432. No database installed or started.

## Next
Use CI’s isolated PostgreSQL service or provision an explicitly disposable local PostgreSQL instance, then run Goose and integration tests. Fix claim max-attempt, idempotency conflict/race handling, and transactional cancellation/failure paths before M1 completion. Do not publish until those tests pass.

## Current gate results
- `go test -count=1 ./...`, `go vet ./...`, `go mod verify`, `go build ./...`, `git diff --check`: passed after latest source changes.
- Real PostgreSQL migration/integration: blocked/not run.
- Race test: blocked/not run.
- GitHub Actions: configured, not executed; no CI SHA.
- Commit/publication: none.

## Deferred roadmap
M3 scheduler; M4 workflows; M5 dashboard/SSE; M6 SDK/CLI/OpenAPI/Compose; M7 hardening/E2E/performance; M8 publication/screenshots.

## Evidence note
Go 1.27.4 runs from Hermes scratch; official archive SHA-256 was verified before extraction. GitHub CLI is authenticated as `0xyz-exe`; `0xyz-exe/goqueue` was not found.
## Deferred roadmap
- PostgreSQL integration/migration verification, worker-runtime completion, scheduler, workflows, dashboard/SSE, SDK/CLI/OpenAPI/Compose, E2E, performance, and publication/screenshots remain pending.
- Race detector: native Windows blocked because CGO is unavailable; CI not run.
- Git history empty; files untracked. No repository created or published.

## Next milestone
Run Goose and integration tests against a dedicated PostgreSQL CI service or disposable local instance. Cover persistence, concurrent claims, delayed jobs, paused queues, idempotency race/conflict, rollback, and constraints. Keep M1 incomplete and do not publish until core tests pass.
