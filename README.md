# Advanced Chat Engine — High-Scale AI Chat Platform

A Go backend for a real-time, streaming AI conversation platform (a ChatGPT-style
service), built to the architecture in [`BLUEPRINT.md`](BLUEPRINT.md). It targets
the design constraints of a system scaling toward 200M DAU / 20M concurrent
connections: low Time-To-First-Token streaming, a dual-gate (request + token)
rate limiter, content-moderation guardrails, durable chat persistence, and
tiered hot/cold storage.

## Architecture

The platform is implemented as a **modular monolith**: one stateless API binary
whose internal packages map one-to-one onto the logical microservices in the
blueprint. The package boundaries are clean enough to split into separately
deployed services later without touching business logic.

```
Client (EventSource/SSE)
      │
      ▼
  API binary (cmd/api) ── stateless, horizontally replicated
      │
      ├─ auth         JWT issue/verify, bcrypt, request middleware
      ├─ conversation thread CRUD, owner-scoped authorization
      ├─ message      moderation → persist → context → LLM stream → token accounting
      ├─ ratelimit    Redis dual-gate sliding-window governor
      ├─ moderation   ingestion content filter
      └─ llm          gateway abstraction over the inference backend (mock provider)
      │
      ▼
  PostgreSQL (primary + read-replica pool)   Redis (rate-limit state)

  Archiver binary (cmd/archiver) ── cold-storage migration daemon → object store
```

### Mapping to the blueprint milestones

| Milestone | Where |
|---|---|
| M1 — Schema, indexes, JWT auth | `migrations/0001_init.sql`, `internal/store`, `internal/auth` |
| M2 — SSE pipeline, LLM gateway, cancellation/backpressure | `internal/httpx/sse.go`, `internal/llm`, `internal/message` |
| M3 — Dual token/request governor, moderation filter | `internal/ratelimit`, `internal/moderation` |
| M4 — Read-replica pool, cold-storage daemon | `internal/store/db.go` (read routing), `internal/archive` |

### Key design decisions

- **Read/write routing** — all writes hit the unsharded primary for ACID
  ordering; reads are round-robined across a replica pool (`store.DB.Read()`),
  absorbing the 90%-read workload. With no replicas configured, reads fall back
  to the primary so the stack runs single-node.
- **Dual-gate rate limiting** — every request is checked against *both* a
  max-requests budget (sliding-window log over a Redis sorted set) and a
  max-token-burn budget (sliding-window counter over per-second hash buckets).
  Both gates are evaluated in a single atomic Lua script, so check-and-increment
  is race-free across the fleet. Token cost is the real cost driver for an LLM
  platform, which requests-only limiting ignores.
- **Durability under disconnect** — the assistant reply is persisted from a
  detached background context, so a client hitting *stop* (which cancels
  generation) still saves the partial reply. No message loss.
- **Tiered storage** — the archiver writes a thread's cold bundle to object
  storage *before* purging the hot rows, so a crash mid-migration can only leave
  a recoverable duplicate, never data loss.
- **SSE over WebSockets** — token delivery is unidirectional, so SSE over HTTP/2
  avoids bi-directional socket overhead. `EventSource` cannot set headers, so the
  stream endpoint also accepts `?access_token=`.

## API

| Method & path | Description |
|---|---|
| `POST /api/auth/register` | Create an account, returns a JWT |
| `POST /api/auth/login` | Authenticate, returns a JWT |
| `GET /api/conversations` | List the user's recent threads |
| `POST /api/conversations` | Start a new thread |
| `PATCH /api/conversations/{id}` | Rename a thread |
| `DELETE /api/conversations/{id}` | Delete a thread and its messages |
| `GET /api/conversations/{id}/messages` | Fetch thread history |
| `POST /api/conversations/{id}/messages` | Send a prompt; streams the reply as SSE |
| `GET /healthz` | Liveness probe |

Protected routes require `Authorization: Bearer <token>` and pass through the
dual-gate rate limiter. The streaming endpoint emits SSE events:
`user_message`, `token` (repeated), `done`, or `error`.

## Running locally

Requires Go 1.25+. With Docker:

```bash
make up                 # start Postgres + Redis (applies migrations)
make run-api            # serve on :8080
make run-archiver       # run the cold-storage daemon
```

Without Docker, point the binaries at your own Postgres/Redis via env vars
(`DATABASE_URL`, `REPLICA_URLS`, `REDIS_ADDR`, `JWT_SECRET`, …; see
`internal/config`). If Redis is unreachable the API logs a warning and falls
back to a node-local in-memory limiter so a dev box still boots.

### Example

```bash
TOKEN=$(curl -s localhost:8080/api/auth/register \
  -d '{"email":"a@b.com","password":"password123"}' | jq -r .token)

CID=$(curl -s localhost:8080/api/conversations \
  -H "Authorization: Bearer $TOKEN" -d '{}' | jq -r .id)

curl -N localhost:8080/api/conversations/$CID/messages \
  -H "Authorization: Bearer $TOKEN" -d '{"content":"Hello!"}'
```

## Testing

```bash
make test               # unit tests, no external dependencies
make up                 # then start dependencies for integration tests
make test-integration   # full stack against live Postgres + Redis
```

Unit tests cover JWT (including alg-confusion rejection), credential validation,
the moderation ruleset, the dual-gate limiter semantics (request + token gates,
window sliding, per-user isolation), mock streaming + cancellation, and the cold
archive round-trip. Integration tests exercise the live HTTP stack: auth guard,
conversation lifecycle, cross-tenant isolation, the SSE streaming pipeline with
persistence/ordering, moderation blocking, Redis rate limiting, and the
archiver's stale-thread migration.

> **Note:** the LLM backend is a deterministic `MockGateway` that streams a canned
> reply word-by-word, so the full pipeline runs without a GPU cluster. Swapping in
> a real provider means implementing the one-method `llm.Gateway` interface; nothing
> else changes.
