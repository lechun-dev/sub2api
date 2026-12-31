-- Multi-provider generation history: openrouter, meta_api, muse_subscription.
ALTER TABLE openrouter_video_generations
    ADD COLUMN IF NOT EXISTS provider VARCHAR(32) NOT NULL DEFAULT 'openrouter';

CREATE INDEX IF NOT EXISTS idx_openrouter_video_generations_user_provider_created
    ON openrouter_video_generations (user_id, provider, created_at DESC);
