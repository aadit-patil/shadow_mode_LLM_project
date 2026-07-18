package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/eval"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
)

type EvalRecord struct {
	RequestID          string                       `json:"request_id"`
	CreatedAt          time.Time                    `json:"created_at"`
	PrimaryModel       string                       `json:"primary_model"`
	CandidateModel     string                       `json:"candidate_model"`
	Request            *llm.ChatCompletionRequest   `json:"request"`
	PrimaryResponse    *llm.ChatCompletionResponse  `json:"primary_response"`
	CandidateResponse  *llm.ChatCompletionResponse  `json:"candidate_response"`
	PrimaryRaw         json.RawMessage              `json:"primary_raw,omitempty"`
	CandidateRaw       json.RawMessage              `json:"candidate_raw,omitempty"`
	PrimaryLatencyMs   int64                        `json:"primary_latency_ms"`
	CandidateLatencyMs int64                        `json:"candidate_latency_ms"`
	PrimaryStatus      int                          `json:"primary_status"`
	CandidateStatus    int                          `json:"candidate_status"`
	CandidateError     string                       `json:"candidate_error,omitempty"`
	PromptTokens       int                          `json:"prompt_tokens"`
	CompletionTokens   int                          `json:"completion_tokens"`
	ShadowSampled      bool                         `json:"shadow_sampled"`
	Eval               *eval.Result                 `json:"eval,omitempty"`
}

type Store interface {
	Ping(ctx context.Context) error
	SaveEval(ctx context.Context, rec *EvalRecord) error
	GetEval(ctx context.Context, requestID string) (*EvalRecord, error)
	Close()
}

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgres(ctx context.Context, dsn string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	s := &PostgresStore{pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *PostgresStore) migrate(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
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
`)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) SaveEval(ctx context.Context, rec *EvalRecord) error {
	reqJSON, err := json.Marshal(rec.Request)
	if err != nil {
		return err
	}
	primResp, err := json.Marshal(rec.PrimaryResponse)
	if err != nil {
		return err
	}
	candResp, err := json.Marshal(rec.CandidateResponse)
	if err != nil {
		return err
	}
	evalJSON, err := json.Marshal(rec.Eval)
	if err != nil {
		return err
	}

	matchStatus := ""
	if rec.Eval != nil {
		matchStatus = string(rec.Eval.MatchStatus)
	}

	_, err = s.pool.Exec(ctx, `
INSERT INTO eval_records (
    request_id, created_at, primary_model, candidate_model, request,
    primary_response, candidate_response, primary_raw, candidate_raw,
    primary_latency_ms, candidate_latency_ms, primary_status, candidate_status,
    candidate_error, prompt_tokens, completion_tokens, shadow_sampled,
    match_status, eval_result
) VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19
)
ON CONFLICT (request_id) DO UPDATE SET
    candidate_response = EXCLUDED.candidate_response,
    candidate_raw = EXCLUDED.candidate_raw,
    candidate_latency_ms = EXCLUDED.candidate_latency_ms,
    candidate_status = EXCLUDED.candidate_status,
    candidate_error = EXCLUDED.candidate_error,
    match_status = EXCLUDED.match_status,
    eval_result = EXCLUDED.eval_result
`,
		rec.RequestID, rec.CreatedAt, rec.PrimaryModel, rec.CandidateModel, reqJSON,
		primResp, candResp, nullableRaw(rec.PrimaryRaw), nullableRaw(rec.CandidateRaw),
		rec.PrimaryLatencyMs, rec.CandidateLatencyMs, rec.PrimaryStatus, rec.CandidateStatus,
		nullIfEmpty(rec.CandidateError), rec.PromptTokens, rec.CompletionTokens, rec.ShadowSampled,
		nullIfEmpty(matchStatus), evalJSON,
	)
	if err != nil {
		return fmt.Errorf("insert eval: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetEval(ctx context.Context, requestID string) (*EvalRecord, error) {
	row := s.pool.QueryRow(ctx, `
SELECT request_id, created_at, primary_model, candidate_model, request,
       primary_response, candidate_response, primary_raw, candidate_raw,
       primary_latency_ms, candidate_latency_ms, primary_status, candidate_status,
       COALESCE(candidate_error,''), prompt_tokens, completion_tokens, shadow_sampled, eval_result
FROM eval_records WHERE request_id = $1
`, requestID)

	var rec EvalRecord
	var reqBytes, primBytes, candBytes, primRaw, candRaw, evalBytes []byte
	var promptTokens, completionTokens *int
	var primLat, candLat *int64
	var primStatus, candStatus *int

	err := row.Scan(
		&rec.RequestID, &rec.CreatedAt, &rec.PrimaryModel, &rec.CandidateModel, &reqBytes,
		&primBytes, &candBytes, &primRaw, &candRaw,
		&primLat, &candLat, &primStatus, &candStatus,
		&rec.CandidateError, &promptTokens, &completionTokens, &rec.ShadowSampled, &evalBytes,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal(reqBytes, &rec.Request)
	_ = json.Unmarshal(primBytes, &rec.PrimaryResponse)
	_ = json.Unmarshal(candBytes, &rec.CandidateResponse)
	rec.PrimaryRaw = primRaw
	rec.CandidateRaw = candRaw
	if primLat != nil {
		rec.PrimaryLatencyMs = *primLat
	}
	if candLat != nil {
		rec.CandidateLatencyMs = *candLat
	}
	if primStatus != nil {
		rec.PrimaryStatus = *primStatus
	}
	if candStatus != nil {
		rec.CandidateStatus = *candStatus
	}
	if promptTokens != nil {
		rec.PromptTokens = *promptTokens
	}
	if completionTokens != nil {
		rec.CompletionTokens = *completionTokens
	}
	if len(evalBytes) > 0 {
		var er eval.Result
		if err := json.Unmarshal(evalBytes, &er); err == nil {
			rec.Eval = &er
		}
	}
	return &rec, nil
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func nullableRaw(r json.RawMessage) any {
	if len(r) == 0 {
		return nil
	}
	return r
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// NopStore persists nothing; used when postgres.enabled=false.
type NopStore struct{}

func (NopStore) Ping(context.Context) error                           { return nil }
func (NopStore) SaveEval(context.Context, *EvalRecord) error          { return nil }
func (NopStore) GetEval(context.Context, string) (*EvalRecord, error) { return nil, fmt.Errorf("store disabled") }
func (NopStore) Close()                                               {}
