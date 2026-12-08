# Product Requirements — GoQueue

## Problem and users
Self-hosting engineering teams need durable asynchronous jobs, scheduling, and operational visibility without a mandatory external broker. Producers submit typed payloads; registered Go handlers execute them.

## Product goals
- Persist jobs and queue configuration in PostgreSQL.
- Support atomic multi-worker claims, lease ownership, and stale-worker fencing.
- Provide a versioned REST API, Go client, CLI, and operational dashboard.
- Offer retries, dead-letter handling, schedules, and bounded DAG workflows.
- Expose operational health and low-cardinality metrics.

## Non-goals
No arbitrary code/shell execution from submitted jobs; no mandatory Redis, Kafka, Kubernetes, or hosted service; no exactly-once execution or rollback of external side effects.

## Requirements and acceptance
1. Job state transitions are explicit and terminal states cannot execute again without authorized replay.
2. Submission, claim, attempt history, and ownership changes are durable and transactional.
3. Idempotency keys are scoped; equal key/equal canonical payload returns the existing job, conflicting payload returns conflict.
4. Claim transactions are short; handler execution holds no database lock. Completion verifies attempt generation and owner.
5. Retries are bounded and persisted; permanent failures do not retry indefinitely.
6. Scheduler occurrences are uniquely identified and committed atomically with enqueue.
7. AuthN/AuthZ protects administrative operations; input, resource, and request limits are enforced.
8. Documentation and tests identify implemented versus planned features accurately.

## Current scope status
Implemented: in-memory domain transition validation and capped exponential delay arithmetic only. Not implemented or verified: persistence, API, authentication, worker, scheduler, workflow, UI, packaging, PostgreSQL integration, and security controls. See TASK.md.
