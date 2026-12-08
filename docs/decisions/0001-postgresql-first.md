# ADR 0001: PostgreSQL as durable queue and coordination store

- Status: Accepted for planned architecture; not implemented.
- Context: Workers need shared durable state and atomic claims; an in-memory queue cannot provide restart recovery or cross-process coordination.
- Decision: Use PostgreSQL as the source of truth. Claim with a short transaction and `FOR UPDATE SKIP LOCKED`, persist owner/attempt generation, commit before running handlers, and fence subsequent updates.
- Consequences: PostgreSQL is required for supported deployment. Delivery is at least once; external side effects may repeat after ambiguous crashes. Real PostgreSQL integration tests are required; SQLite/mocks cannot prove locking behavior.
- Revisit if: an actual deployment constraint justifies an alternative store and equivalent semantics can be demonstrated.
