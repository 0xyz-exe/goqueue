# GoQueue

[![CI](https://github.com/0xyz-exe/goqueue/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/0xyz-exe/goqueue/actions/workflows/ci.yml) [![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go)](https://go.dev/dl/) [![PostgreSQL](https://img.shields.io/badge/PostgreSQL-backed-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/) [![MIT License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE) [![Development status](https://img.shields.io/badge/status-active%20development-orange)](TASK.md)

GoQueue is a self-hosted, PostgreSQL-backed job queue written in Go. It provides durable job storage, bounded worker execution, lease-based ownership, durable retries, and expired-lease recovery. The project is under active development toward distributed scheduling and task orchestration; it is **not production-ready**.

Project verification and limitations: [Engineering status](docs/ENGINEERING-STATUS.md) · [Security policy](SECURITY.md).

## Status

The durable worker and expired-lease recovery have PostgreSQL-backed CI coverage, including Linux race tests. The project still lacks DLQ replay, process-crash recovery tests, broad multi-runtime verification, and several other product milestones. See the [verified task ledger](TASK.md) for exact scope and evidence.

## Dashboard screenshots

Original Playwright captures from [CI #48466643417](https://github.com/0xyz-exe/goqueue/actions/runs/48466643417), showing synthetic demonstration data in a disposable PostgreSQL database (not a production deployment).

![Dark dashboard overview](docs/screenshots/01-overview-dark.png)

<details>
<summary>Light mode, login and mobile views</summary>

![Light dashboard overview](docs/screenshots/02-overview-light.png)

![Dashboard sign-in](docs/screenshots/03-login.png)

| Mobile dark | Mobile light |
| --- | --- |
| <img src="docs/screenshots/04-mobile-dark.png" alt="Mobile dark overview" width="260" /> | <img src="docs/screenshots/05-mobile-light.png" alt="Mobile light overview" width="260" /> |

</details>

## Overview and implemented features

GoQueue has a versioned HTTP API for submitting jobs and managing queues, a PostgreSQL store, and a separate worker command. The API uses one configured bearer key. Workers claim only eligible jobs, execute registered handlers outside database transactions, renew leases, and persist fenced outcomes.

- PostgreSQL persistence for queues, jobs, execution attempts, and idempotency keys.
- Atomic concurrent job claiming, with queue pause and scheduled-time eligibility.
- Canonical JSON payload idempotency; conflicting reuse is rejected.
- Bounded worker concurrency, registered task types, execution timeout, lease renewal, and handler panic containment.
- Transactional, ownership- and generation-checked completion/failure.
- Durable retry eligibility, attempt exhaustion, dead-letter transitions, and bounded recovery of expired leases.
- Authenticated REST API; bounded request bodies and pagination inputs.
- Health and database-readiness endpoints.
- Authenticated responsive Go HTML overview with PostgreSQL-backed job-state totals, queue list, recent jobs, active worker heartbeats, and dark/light theme toggle. Dashboard currently supports overview only; management actions and detail pages are not implemented.

The shipped worker command currently registers only `json.transform`; it validates JSON and otherwise performs no transformation. The runtime has a Go handler registry, but there is no supported public extension API or CLI option for registering application handlers.

## Architecture

```mermaid
flowchart LR
    Client[API client] -->|Bearer-authenticated REST| API[Go API server]
    API -->|submit, inspect, manage queues| DB[(PostgreSQL)]
    DB -->|eligible job, atomic claim| Worker[Durable worker runtime]
    Worker -->|registered task type| Handler[Task handler]
    Worker -->|renew owner lease| DB
    Handler -->|success or error| Worker
    Worker -->|fenced transactional outcome| DB
    Worker -->|periodic bounded recovery| DB
    DB -->|retry_wait / dead_lettered| DB
```

Workers execute outside claim transactions. PostgreSQL `FOR UPDATE SKIP LOCKED` claim/recovery transactions and conditional owner/generation checks serialize state changes. See [ARCHITECTURE.md](ARCHITECTURE.md); it also records target designs, which are not all implemented.

## Job lifecycle

```mermaid
stateDiagram-v2
    [*] --> pending: submit, immediately eligible
    [*] --> scheduled: submit, run_at is in the future
    pending --> running: atomic claim
    scheduled --> running: claim when eligible
    retry_wait --> running: claim when eligible
    running --> completed: successful handler, fenced commit
    running --> retry_wait: retryable failure, attempts remain
    running --> dead_lettered: permanent failure or attempts exhausted
    running --> retry_wait: lease expires, attempts remain
    pending --> cancelled: cancel
    scheduled --> cancelled: cancel
    retry_wait --> cancelled: cancel
```

A claim increments the attempt and execution generation and records the worker. Lease recovery finalizes the matching running attempt before changing the job. Stale generations cannot renew or finalize a recovered execution. Terminal jobs have no replay endpoint today.

## Reliability and delivery semantics

- Durable PostgreSQL job persistence.
- Atomic claims and bounded active worker execution.
- Ownership validation and generation fencing on renewals and outcomes.
- Lease renewal and bounded expired-lease recovery.
- Persisted retry timestamps, attempt exhaustion, and transactional attempt/job finalization.

Delivery is **at least once**, not exactly once. Idempotency prevents duplicate submissions only when callers supply the same scoped idempotency key and canonical payload. It does not prevent duplicate execution after interruption or duplicate external side effects. Handlers that call external systems need their own idempotency strategy. Process-level crash recovery and broad independent-runtime behavior remain unverified.

## Technology stack

- Go `1.27.5` (`go.mod` directive)
- PostgreSQL with `pgx/v5`
- Goose SQL migrations
- Go `net/http`, standard `flag`, `log/slog`
- GitHub Actions quality, PostgreSQL integration, and Linux race jobs

## Prerequisites

- Go 1.27.5 or a compatible toolchain honoring the `go.mod` directive.
- PostgreSQL accessible to API/worker. CI uses PostgreSQL 17.6; other versions are not certified here.
- Git.

No Docker Compose deployment is configured. Unit tests do not require local PostgreSQL; database integration tests require a test DSN.

## Quick start

From the repository root, configure an existing PostgreSQL database and a strong API key, apply migrations, start the API:

```sh
export DATABASE_URL='postgres://goqueue:replace-me@127.0.0.1:5432/goqueue?sslmode=disable'
export GOQUEUE_API_KEY="$(openssl rand -hex 32)"
go run ./cmd/goqueue migrate
go run ./cmd/goqueue serve -addr 127.0.0.1:8080
```

PowerShell:

```powershell
$env:DATABASE_URL = 'postgres://goqueue:replace-me@127.0.0.1:5432/goqueue?sslmode=disable'
$env:GOQUEUE_API_KEY = ([Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))).ToLowerInvariant()
go run ./cmd/goqueue migrate
go run ./cmd/goqueue serve -addr 127.0.0.1:8080
```

The PostgreSQL user/database must already exist and permit migrations. `migrate` reads `migrations/` relative to the current directory. The sample DSN is illustrative; replace its credentials. Do not commit secrets.

### Local installation and migrations

```sh
git clone https://github.com/0xyz-exe/goqueue.git
cd goqueue
go mod download
cp .env.example .env # reference only; binaries do not load .env automatically
```

Set `DATABASE_URL` and `GOQUEUE_API_KEY` in your environment. Apply schema migrations before starting services:

```sh
go run ./cmd/goqueue migrate
```

The command runs Goose `UpContext` against `migrations/`; run it from the repository root.

## Run the API server

```sh
go run ./cmd/goqueue serve -addr 127.0.0.1:8080
```

The API key must be at least 32 characters. Default listen address: loopback `127.0.0.1:8080`. `/healthz` checks process health; `/readyz` pings PostgreSQL. Remote deployment/TLS configuration is not provided; do not expose this development server directly to untrusted networks.

## Run workers

In another process with the same `DATABASE_URL`, after creating a queue:

```sh
go run ./cmd/goqueue worker --id worker-1 --queue default --concurrency 4
```

Omit `--queue` to claim across queues. `--id` is required; use a unique ID per running process. The CLI registers only the built-in `json.transform` task. It accepts valid JSON and returns success; invalid JSON is permanent failure.

| Flag | Type | Default | Meaning |
|---|---|---:|---|
| `--id` | string | required | Worker process identity |
| `--queue` | string | empty | Restrict queue; empty means all queues |
| `--concurrency` | integer | `4` | Maximum active executions |
| `--lease` | duration | `30s` | Execution lease duration |
| `--renew-every` | duration | `10s` | Renewal interval, shorter than lease |
| `--poll` | duration | `250ms` | Initial idle polling interval |
| `--poll-max` | duration | `5s` | Maximum polling backoff |
| `--timeout` | duration | `5m` | Handler timeout |
| `--shutdown-grace` | duration | `30s` | Cooperative drain period |
| `--retry-base` | duration | `1s` | Base retry delay |
| `--retry-max` | duration | `5m` | Maximum retry delay |

Go cannot forcibly stop arbitrary handlers that ignore cancellation. Bounded process exit behavior for a non-cooperative handler is not verified.

## Environment variables

| Variable | Type | Default | Required | Purpose |
|---|---|---|---|---|
| `DATABASE_URL` | PostgreSQL DSN | none | Yes | Used by migrate, serve, worker |
| `GOQUEUE_API_KEY` | string | none | API only | Bearer key; serve requires at least 32 characters |
| `GOQUEUE_TEST_DATABASE_URL` | PostgreSQL DSN | none | Integration tests | Local DB-gated tests skip if absent |
| `GOQUEUE_REQUIRE_INTEGRATION` | string | unset | CI integration job | `1` makes missing integration DSN a test failure |

`.env.example` lists the two runtime values. GoQueue does not automatically load `.env`; worker configuration uses CLI flags.

## REST API

All `/api/v1/` routes require an `Authorization: Bearer` header containing `GOQUEUE_API_KEY`. `/healthz` and `/readyz` do not require authentication. JSON request bodies are limited to 1 MiB and reject unknown fields.

| Method | Endpoint | Auth | Purpose |
|---|---|---|---|
| `GET` | `/healthz` | No | Process health |
| `GET` | `/readyz` | No | PostgreSQL readiness |
| `POST` | `/api/v1/queues` | Yes | Create queue (`id`, optional `max_attempts`) |
| `GET` | `/api/v1/queues` | Yes | List queues |
| `POST` | `/api/v1/queues/{id}/pause` | Yes | Pause claims for queue |
| `POST` | `/api/v1/queues/{id}/resume` | Yes | Resume queue claims |
| `POST` | `/api/v1/jobs` | Yes | Submit a job |
| `GET` | `/api/v1/jobs?limit=50&offset=0` | Yes | List jobs |
| `GET` | `/api/v1/jobs/{id}` | Yes | Get job |
| `GET` | `/api/v1/jobs/{id}/attempts` | Yes | Inspect attempts |
| `POST` | `/api/v1/jobs/{id}/cancel` | Yes | Cancel eligible non-running job |

One shared bearer key does not provide per-user/queue authorization. DLQ APIs, replay, API key management, scheduler, workflow, and metrics endpoints are not implemented.

### Create a queue and submit a job

```sh
curl -sS -X POST http://127.0.0.1:8080/api/v1/queues \
  -H "Authorization: Bearer $GOQUEUE_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"id":"default","max_attempts":5}'

curl -sS -X POST http://127.0.0.1:8080/api/v1/jobs \
  -H "Authorization: Bearer $GOQUEUE_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"queue":"default","task_type":"json.transform","payload":{"message":"hello"},"max_attempts":3}'
```

A new job returns `201` with fields `id`, `queue`, `task_type`, `payload`, `status`, `priority`, `attempts`, `max_attempts`, `run_at`, `created_at`, `generation`. Same-key/same-canonical-payload resubmission returns `200`; conflicting payload returns `409`. Add `"idempotency_scope":"producer-1","idempotency_key":"request-123"` to opt in.

```sh
curl -sS -H "Authorization: Bearer $GOQUEUE_API_KEY" \
  'http://127.0.0.1:8080/api/v1/jobs?limit=20&offset=0'

curl -sS -H "Authorization: Bearer $GOQUEUE_API_KEY" \
  http://127.0.0.1:8080/api/v1/jobs/JOB_ID/attempts

curl -i -X POST -H "Authorization: Bearer $GOQUEUE_API_KEY" \
  http://127.0.0.1:8080/api/v1/jobs/JOB_ID/cancel
```

Replace `JOB_ID` with the returned UUID. Cancelling a running job is not a force-stop operation.

## Handler development and retry behavior

The durable runtime has a Go handler registry and typed retryable/permanent error outcomes, but the CLI currently registers only `json.transform`. Since the runtime packages are under Go's `internal/` import boundary, they are not a stable external-module API. For application-specific handlers today, modify/fork `cmd/goqueue/worker.go`; a public SDK/handler API is planned, not available.

Retryable errors schedule durable retry using capped exponential delay (`--retry-base`, `--retry-max`) while attempts remain. Permanent failures and exhausted attempts become terminal; expired leases retry or dead-letter based on remaining budget. Workers do not sleep while holding a claim. There is no DLQ replay endpoint.

## Project structure

```text
.
├── cmd/goqueue/                 # migrate, serve, worker commands
├── internal/httpapi/            # versioned API and request validation
├── internal/job/                # lifecycle transitions and retry delay
├── internal/store/postgres/     # PostgreSQL persistence and transactions
├── internal/worker/             # handler registry and runtimes
├── migrations/                  # Goose schema migrations
├── .github/workflows/ci.yml     # quality, PostgreSQL integration, race
├── ARCHITECTURE.md
├── PRD.md
├── SECURITY.md
├── TASK.md
└── TECHSTACK.md
```

## Testing and CI

Local quality checks:

```sh
go test -count=1 ./...
go vet ./...
go mod verify
go build ./...
git diff --check
```

Security scans:

```sh
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
go run github.com/zricethezav/gitleaks/v8@v8.30.1 detect --source . --config .gitleaks.toml --redact --exit-code 1
```

PostgreSQL integration tests use `GOQUEUE_TEST_DATABASE_URL`; locally they skip if unset. CI sets `GOQUEUE_REQUIRE_INTEGRATION=1`, migrates a PostgreSQL service, and runs them. Linux CI runs `go test -race -count=1 ./...`; native Windows race testing is not claimed. CI also runs govulncheck and Gitleaks. Coverage has not been measured.

Latest recorded implementation verification: [CI #48466643248](https://github.com/0xyz-exe/goqueue/actions/runs/48466643248) and [dashboard E2E #48466643417](https://github.com/0xyz-exe/goqueue/actions/runs/48466643417) both passed on `a81ddc429ed5c1b9158c65e1716b4cf07bcbafcb`.

## Security model

The API requires a configured shared bearer key, compares it in constant time, rejects unconfigured/short keys, bounds request bodies, validates inputs, and uses parameterized PostgreSQL queries. Keep PostgreSQL private, protect the credential, and apply network/TLS controls before any remote use. Scoped authorization, rate limits, key rotation management, automated security scans, and an independent security audit are absent. Never submit secrets in payloads. Failure summaries are sanitized; payload confidentiality and external side effects remain operator responsibilities.

See [SECURITY.md](SECURITY.md) for the current security policy and outstanding controls.

## Limitations and roadmap

| Milestone | Scope | Status |
|---|---|---|
| M0 — Foundation | Domain, PostgreSQL/API baseline | In progress; acceptance audit incomplete |
| M1 — Durable queue core | Persistence, API, queues, idempotency, state correctness | In progress; critical acceptance gaps remain |
| M2 — Reliable worker | Outcomes, leases, retries, recovery, replay, crash/shutdown verification | In progress; replay and process tests remain |
| M3 — Distributed scheduler | Durable recurring/cron scheduling and recovery | Planned |
| M4 — DAG workflows | Dependencies, parallel execution, recovery | Planned |
| M5 — Dashboard and SSE | Operational UI and live updates | Planned |
| M6 — SDK, CLI, deployment | Public SDK, CLI, OpenAPI, Docker, runbooks | Planned |
| M7 — Engineering hardening | Security scans, process reliability, E2E, accessibility, performance | In progress; dependency and secret scanning run in CI, broader requirements pending |
| M8 — Documentation and screenshots | Final docs and real application screenshots | In progress; overview dashboard published; CI browser verification passed and five screenshot captures are included |

Other gaps: broad independent-worker verification, process-level crash recovery, bounded exit for non-cooperative handlers, database interruption/ambiguous-commit tests, comprehensive API authorization, restart persistence proof, remaining M0/M1 acceptance, broader dashboard browser coverage. The dashboard is overview-only; management/detail pages and release-readiness verification remain pending. The project is not production-ready.

## Contributing

Issues and focused pull requests are welcome. Run formatting, tests, vet, module verification, and build before submitting. PostgreSQL behavior should have integration coverage; required CI integration tests must not silently skip. Keep docs aligned with code and do not commit credentials or local database data. See [TASK.md](TASK.md) for current evidence and gaps.

## License

MIT; see [LICENSE](LICENSE).
