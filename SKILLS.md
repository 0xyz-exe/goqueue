# Reusable Engineering Workflows

Project-local engineering notes; not globally installed Hermes skills.

## PostgreSQL queue claiming
- Purpose: atomically claim eligible jobs across independent workers.
- Inputs: PostgreSQL schema, queue filters, owner ID, lease duration.
- Procedure: short transaction; lock eligible rows with `FOR UPDATE SKIP LOCKED`; persist attempt/generation, owner and lease; commit before execution; fence renewal and outcome updates by owner plus generation.
- Verify: real PostgreSQL tests with simultaneous workers; assert unique claim generations, paused/delayed exclusion, stale completion rejection, and rollback behavior.
- Acceptance: no duplicates within a current generation; no database lock held during handler execution.
- Failure modes: stale owner updates, expired lease ordering, unbounded transaction, duplicate side effects after ambiguous external completion.

## Worker recovery and fencing
- Purpose: recover committed jobs after worker interruption without letting stale work overwrite newer state.
- Inputs: lease policy, worker lifecycle, retry policy, handler cancellation contract.
- Procedure: heartbeat/renew using exact claim token; reclaim only expired leases; stop and join heartbeat before final conditional update; use bounded drain then cooperative cancellation.
- Verify: separate processes, process termination, expiry recovery, and stale-token negative tests against the production database path.
- Acceptance: committed jobs remain durable; only matching claim generation can mutate execution result.
- Failure modes: resetting live claims at startup, completing after lease loss, assuming Go can forcibly terminate a goroutine.

Current repository contains no queue storage or worker runtime; workflows above are guidance only.
