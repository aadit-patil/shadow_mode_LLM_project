-- Eval records for shadow mode primary vs candidate comparison.
CREATE TABLE IF NOT EXISTS eval_records (
    request_id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    primary_model TEXT NOT NULL,
    candidate_model TEXT NOT NULL,
    request JSONB NOT NULL,
    primary_response JSONB,
    candidate_response JSONB,
    primary_raw JSONB,
    candidate_raw JSONB,
    primary_latency_ms BIGINT,
    candidate_latency_ms BIGINT,
    primary_status INT,
    candidate_status INT,
    candidate_error TEXT,
    prompt_tokens INT,
    completion_tokens INT,
    shadow_sampled BOOLEAN NOT NULL DEFAULT TRUE,
    match_status TEXT,
    eval_result JSONB
);

CREATE INDEX IF NOT EXISTS idx_eval_records_created_at ON eval_records (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_records_match_status ON eval_records (match_status);
