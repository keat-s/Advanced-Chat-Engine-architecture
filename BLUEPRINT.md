# Comprehensive Blueprint: High-Scale AI Chat Platform

This document is the source-of-truth product and engineering blueprint that this
repository implements. See [`README.md`](README.md) for how the code maps onto it.

---

## Part 1: Product Requirement Document (PRD)

### 1. Executive Summary & Project Goal
Build a highly scalable, real-time AI conversation platform for private,
text-based interactions between users and an LLM. The core value is low-latency,
word-by-word streaming responses with fully persistent conversation history
across multiple devices.

### 2. User & Scale Profile
- **Target Capacity:** scale from MVP up to 200M Daily Active Users / 1B Weekly Active Users.
- **Peak Load:** 20M concurrent connections, ~70,000 prompt writes per second.
- **Target User:** general consumers demanding instant feedback and zero data loss.

### 3. Functional Requirements
- **User Accounts:** secure registration, login, session persistence, tiered accounts (Free vs. Paid).
- **Conversation Management:** full CRUD on chat sessions — new thread, dynamic titles, history fetch, delete.
- **Token-Optimized Rate Limiting:** dual-gate per user — max HTTP requests *and* max token burn per window, by tier.
- **Streaming Content Delivery:** Server-Sent Events (SSE) pushing tokens as they generate.
- **Content Moderation Guardrails:** inline ingestion filtering to block harmful prompts before LLM submission.

### 4. Non-Functional Requirements
- **Availability:** 99.9% uptime (≤ 43 min downtime/month).
- **Latency:** Time-To-First-Token under 2s globally for standard/mini pathways.
- **Data Integrity:** zero message loss (100% durability) for saved chat states.
- **Storage Efficiency:** tiered storage — active threads in relational tables, stale chats in cold object storage.

---

## Part 2: Engineering Roadmap

### Architecture Topology
- **Client Layer:** React/Next.js frontend using native EventSource APIs.
- **Routing Layer:** Edge CDNs → L4 Load Balancer → API Gateway (SSL termination, routing).
- **Compute Services:** stateless Go microservices (Auth, Conversation, Rate Limiter, Moderation, LLM Gateway).
- **Persistence Layer:** Redis Cluster (cache/rate-limits) + unsharded primary PostgreSQL with 20–50 read replicas + object storage (cold archive).

### Milestone 1 — Core Foundation & Storage
- [x] PostgreSQL tables for `users`, `conversations`, `messages`.
- [x] Indexes: `users(email)`; `conversations(user_id, created_at DESC)`; `messages(conversation_id, created_at ASC)`.
- [x] JWT creation/verification in the stateless Auth service.

### Milestone 2 — Streaming & Gateway
- [x] SSE pipeline streaming tokens to standard browser clients.
- [x] LLM proxy gateway abstraction over the inference backend.
- [x] Backpressure / client cancellation aborting generation mid-stream.

### Milestone 3 — Security, Guardrails, Rate Limiting
- [x] Dual token/request governor via Redis atomic sliding-window scripts.
- [x] Content-moderation middleware validating payloads before dispatch.

### Milestone 4 — Horizontal Scaling & Tiered Archive
- [x] Read-replica pool routing for the 90% read-heavy workload.
- [x] Cold-storage migration daemon offloading stale conversations to object storage.

---

## Part 3: Architectural Ground Truths

- **Language:** Go — lightweight goroutines for many persistent connections.
- **Database:** unsharded primary PostgreSQL (ACID, sequential chat consistency); reads scaled via 20–50 replicas (90% read / 10% write).
- **Caching & Limits:** Redis Cluster for real-time sliding-window rate limiting (requests *and* token burn).
- **Real-time:** SSE over HTTP/2 instead of WebSockets (unidirectional token streaming).

### Database Schema (PostgreSQL)

```sql
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    tier VARCHAR(50) NOT NULL DEFAULT 'free',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_users_email ON users(email);

CREATE TABLE conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title VARCHAR(255) DEFAULT 'New Chat',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_conversations_user_timeline ON conversations(user_id, created_at DESC);

CREATE TABLE messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role VARCHAR(50) NOT NULL,
    content TEXT NOT NULL,
    token_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_messages_sequence ON messages(conversation_id, created_at ASC);
```

> The implemented schema in `migrations/0001_init.sql` adds an `archived` flag
> and a scan index on `conversations` to support the cold-storage daemon; it is
> otherwise identical to the above.
