-- Durable metadata for the OpenRouter video page history.
-- MP4 files live under the private data dir; rows keep prompt/cost/status
-- after the seven-day file retention window.
CREATE TABLE IF NOT EXISTS openrouter_video_generations (
    id BIGSERIAL PRIMARY KEY,
    job_id VARCHAR(255) NOT NULL UNIQUE,
    user_id BIGINT NOT NULL,
    api_key_id BIGINT,
    group_id BIGINT,
    account_id BIGINT,
    model VARCHAR(255) NOT NULL DEFAULT '',
    prompt TEXT NOT NULL DEFAULT '',
    resolution VARCHAR(32) NOT NULL DEFAULT '',
    duration_seconds INTEGER NOT NULL DEFAULT 0,
    aspect_ratio VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    usage_cost NUMERIC(20,8),
    error_message TEXT NOT NULL DEFAULT '',
    file_name VARCHAR(255) NOT NULL DEFAULT '',
    file_size BIGINT NOT NULL DEFAULT 0,
    content_type VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_openrouter_video_generations_user_created
    ON openrouter_video_generations (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_openrouter_video_generations_status_updated
    ON openrouter_video_generations (status, updated_at);

CREATE INDEX IF NOT EXISTS idx_openrouter_video_generations_expires_at
    ON openrouter_video_generations (expires_at);
