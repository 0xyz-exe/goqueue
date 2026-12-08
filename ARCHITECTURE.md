# Architecture

## Implemented architecture
The repository currently provides a Go API server and a separate durable worker command backed by PostgreSQL. Migrations run explicitly before startup; no external broker is required. A distributed scheduler, dashboard, and workflows are not implemented.

## Claim and execution protocol
1. In a short transaction, select an eligible job from an unpaused queue, ordered by priority and eligibility time, using `FOR UPDATE SKIP LOCKED`. Queue-scoped claims apply an explicit queue predicate.
2. Set the job to running, increment attempt and execution generation, store worker identity and lease expiry, create attempt history, then commit.
3. Execute the registered handler outside the transaction with a bounded context; renew ownership in separate updates conditional on job ID, generation, owner, and live lease.
4. Complete or fail through transactional updates of the job and matching attempt, requiring current ownership and generation. Stale workers cannot overwrite a newer generation.
5. A bounded `FOR UPDATE SKIP LOCKED` recovery transaction finalizes expired attempts and schedules retry or dead-letters at exhaustion. Claims do not directly reclaim expired running rows.

Delivery is at least once. Fencing protects GoQueue database state, not arbitrary external effects. Handlers with external effects need their own idempotency or outbox/inbox strategy.

## Transactions and cancellation
Job insertion and optional idempotency keys are persisted in PostgreSQL. Equal scoped key/equal canonical payload resolves to the existing job; conflicting payload returns a conflict. Cancellation currently applies to pending, scheduled, or retry-wait jobs; it does not stop a running handler. Worker shutdown attempts a cooperative drain; bounded process exit for handlers ignoring cancellation is not verified.

## Recovery and limitations
PostgreSQL CI verifies migrations, recovery decisions, attempt finalization, stale completion fencing, and concurrent recovery. Process-level crash/restart recovery, broad independent-worker behavior, uncertain commit reconciliation, and production deployment recovery are not yet verified. A crash after an external side effect but before durable completion can repeat that effect. Database errors fail claims/finalization rather than being treated as success.
