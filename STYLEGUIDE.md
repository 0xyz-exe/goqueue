# Style Guide

- Run `gofmt` on all Go source.
- Prefer the standard library; add dependencies only for a concrete requirement.
- Propagate `context.Context` through I/O boundaries; return errors with useful context.
- Validate untrusted input at boundaries; bound request, payload, concurrency, and retry resources.
- Use UTC for persisted times and explicit database constraints for invariants.
- Never log credentials or raw sensitive payloads.
- Keep handlers small; domain rules belong outside transport and storage code.
- Tests should verify observable invariants, including negative and concurrent paths.
