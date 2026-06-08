-- Milestone 1: Core schema for the high-scale AI chat platform.
-- Designed for an unsharded primary PostgreSQL with a read-replica pool.
-- Indexes are explicit to avoid sequential table scans under read pressure.

-- 1. Users Table
CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    tier VARCHAR(50) NOT NULL DEFAULT 'free', -- 'free', 'paid'
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
-- Optimized credential lookup. The UNIQUE constraint already creates an index,
-- but we declare it explicitly to match the architectural source of truth.
CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);

-- 2. Conversations Table
CREATE TABLE IF NOT EXISTS conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title VARCHAR(255) DEFAULT 'New Chat',
    archived BOOLEAN NOT NULL DEFAULT FALSE, -- set once migrated to cold object storage
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
-- Optimized for fetching the sidebar list of recent active chats.
CREATE INDEX IF NOT EXISTS idx_conversations_user_timeline
    ON conversations(user_id, created_at DESC);
-- Optimized for the cold-storage daemon scanning stale threads.
CREATE INDEX IF NOT EXISTS idx_conversations_archive_scan
    ON conversations(archived, updated_at ASC);

-- 3. Messages Table
CREATE TABLE IF NOT EXISTS messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role VARCHAR(50) NOT NULL, -- 'user', 'assistant', 'system'
    content TEXT NOT NULL,
    token_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
-- Optimized for reconstructing sequential thread history chronologically.
CREATE INDEX IF NOT EXISTS idx_messages_sequence
    ON messages(conversation_id, created_at ASC);
