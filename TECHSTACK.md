# Technology Stack

| Area | Choice | Status |
|---|---|---|
| Language | Go 1.27.5 | Patch upgrade in `go.mod`; see CI for verification |
| HTTP | Go `net/http` | Implemented API server |
| Persistence | PostgreSQL, `pgx/v5` | Implemented; CI integration-tested |
| Migrations | Goose | Implemented under `migrations/` |
| UI | Dashboard / SSE | Planned; not implemented |
| Tests | Go standard testing; PostgreSQL integration | Implemented; CI runs PostgreSQL integration and race jobs |
| Delivery | Docker / Compose | Not configured |

Direct dependencies include `github.com/google/uuid`, `github.com/jackc/pgx/v5`, and `github.com/pressly/goose/v3`; see `go.mod` and `go.sum` for pinned versions and transitive dependencies.