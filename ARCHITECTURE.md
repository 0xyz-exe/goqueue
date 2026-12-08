# Architecture

## Status
Only `internal/job` domain logic exists. This document records a planned architecture, not deployed behavior.

## Target design
Single Go service binary with API, worker, and scheduler roles; PostgreSQL is the durable coordination boundary. PostgreSQL migrations are versioned and run explicitly before application startup. No external broker is required.

## Claim and execution protocol
1. In a short transaction, select eligible, unpaused-queue jobs ordered by priority and eligibility time using `FOR UPDATE SKIP LOCKED`.
2. Transition the selected job to running, increment attempt/generation, store worker identity and lease expiry, insert attempt history, commit.
3. Execute the registered handler outside the transaction with a bounded context; renew ownership in separate short updates conditioned on job ID, generation, and owner.
4. Complete, retry, or dead-letter via conditional update requiring the same owner and generation. Stale workers affect zero rows and cannot overwrite newer state.
5. Reclaim only expired leases. Persist retry eligibility; never sleep while holding a claim lock.

Delivery is at least once. Fencing protects GoQueue database state, not arbitrary external effects. Handlers should use downstream idempotency keys or transactional outbox/inbox designs.

## Transactions and cancellation
Job insertion and idempotency record are atomic. Idempotency key uniqueness is scoped to producer/tenant. Same key and same canonical payload resolves to the original job; different payload conflicts. Cancellation is cooperative: signal the handler context and persist the request; Go cannot safely kill arbitrary goroutines.

## Recovery and limitations
Committed pending work survives service restart. Expired leases become claimable after the lease deadline. A crash after an external side effect but before durable completion is ambiguous and may repeat. Database outages must fail closed for claims and completion. These behaviors remain design requirements until implemented and integration-tested against PostgreSQL.
