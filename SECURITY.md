# Security Policy

## Current status
GoQueue is an early development project with a bearer-key-protected REST API and PostgreSQL-backed worker. It uses a single shared API key; scoped authorization, rate limiting, and independent security review are not implemented. CI runs govulncheck and Gitleaks. CI run [48799371125](https://github.com/0xyz-exe/goqueue/actions/runs/48799371125) reported three Go 1.27.4 standard-library advisories (GO-2026-7052, GO-2026-7038, GO-2026-7037); `go.mod` now requires the reported fixed patch 1.27.5. Verify the new scan before claiming remediation; these checks do not constitute a security audit. Do not expose it directly to untrusted networks or submit sensitive data. No production deployment is claimed.

## Planned threat model
Assets: job payloads/results, API credentials, database contents, worker ownership state. Principals: producers, administrators, workers, database operators. Boundaries: HTTP clients, task handlers, PostgreSQL, deployment network.

| Threat | Planned control |
|---|---|
| Unauthenticated access / IDOR | Authentication and per-operation authorization; ownership checks |
| SQL injection | Parameterized SQL; strict filters and sorting allowlists |
| Malicious/oversized payloads | Bounded request size, schema validation, queue limits |
| Credential leakage | Hash API keys at rest; redaction; no secrets in logs/examples |
| Stale workers | Lease generation fencing on every execution update |
| Retry/resource amplification | Bounded attempts, payload sizes, concurrency, rate limits |
| Arbitrary code execution | Registered task types only; never execute submitted code or shell commands |
| XSS/CSRF | Contextual HTML escaping, CSP/security headers, CSRF protection for browser mutations |
| External side-effect duplication | At-least-once documentation and handler idempotency guidance |
| Supply-chain risk | Pinned dependencies, Go vulnerability and secret scans in CI |

These are planned controls, not present protections. Report vulnerabilities through GitHub Security Advisories when enabled; otherwise open a private contact channel with the maintainers before public disclosure.
