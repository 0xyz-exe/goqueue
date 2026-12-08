# Technology Stack

| Area | Choice | Status |
|---|---|---|
| Language | Go 1.27.4 toolchain | Local toolchain verified; module pins 1.27.4 |
| HTTP | `net/http` | Planned |
| Persistence | PostgreSQL, `database/sql`/pgx | Planned; not present |
| Migrations | Goose | Planned; not present |
| UI | Go templates, HTML/CSS, minimal JS, SSE | Planned; not present |
| Tests | Go standard testing; real PostgreSQL integration | Domain tests exist; PostgreSQL tests absent |
| Delivery | Docker/Compose | Docker CLI exists, daemon unavailable; not configured |

Dependencies are currently standard-library only. Avoid adding infrastructure until a requirement needs it.