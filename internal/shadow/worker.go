package shadow

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/config"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/eval"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/inference"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/prettylog"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/redact"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/store"
)

type Job struct {
	RequestID        string
	Request          *llm.ChatCompletionRequest
	PrimaryModel     string
	CandidateModel   string
	PrimaryResponse  *llm.ChatCompletionResponse
	PrimaryRaw       json.RawMessage
	PrimaryStatus    int
	PrimaryLatencyMs int64
	CreatedAt        time.Time
}

type Dispatcher struct {
	enabled    bool
	sampleRate float64
	queue      chan Job
	dropped    *metrics.Metrics
	log        *slog.Logger
}

func NewDispatcher(enabled bool, sampleRate float64, queueSize int, m *metrics.Metrics, log *slog.Logger) *Dispatcher {
	return &Dispatcher{
		enabled:    enabled,
		sampleRate: sampleRate,
		queue:      make(chan Job, queueSize),
		dropped:    m,
		log:        log,
	}
}

// Enqueue is non-blocking. Never waits; drops when full.
// This is the only place jobs are appended onto the shadow queue channel.
func (d *Dispatcher) Enqueue(job Job) bool {
	if !d.enabled {
		d.log.Info("shadow enqueue skipped — shadow disabled",
			"request_id", job.RequestID,
			"primary_model", job.PrimaryModel,
			"candidate_model", job.CandidateModel,
		)
		return false
	}
	if d.sampleRate < 1.0 && rand.Float64() > d.sampleRate {
		d.log.Info("shadow enqueue skipped — not sampled",
			"request_id", job.RequestID,
			"sample_rate", d.sampleRate,
			"primary_model", job.PrimaryModel,
			"candidate_model", job.CandidateModel,
		)
		return false
	}
	select {
	case d.queue <- job:
		// Job successfully appended to buffered channel (in-memory queue).
		d.log.Info("shadow job appended to queue",
			"request_id", job.RequestID,
			"queue", fmt.Sprintf("%d/%d", len(d.queue), cap(d.queue)),
			"candidate_model", job.CandidateModel,
		)
		return true
	default:
		d.dropped.ShadowDropped.Inc()
		d.log.Warn("shadow queue full, dropping job",
			"request_id", job.RequestID,
			"queue_cap", cap(d.queue),
		)
		return false
	}
}

func (d *Dispatcher) Queue() <-chan Job {
	return d.queue
}

type WorkerPool struct {
	client     *inference.Client
	store      store.Store
	metrics    *metrics.Metrics
	log        *slog.Logger
	evalCfg    config.EvalConfig
	strategy   eval.Strategy
	maxRetries int
	queue      <-chan Job
	wg         sync.WaitGroup
	cancel     context.CancelFunc
}

func NewWorkerPool(
	client *inference.Client,
	st store.Store,
	m *metrics.Metrics,
	log *slog.Logger,
	evalCfg config.EvalConfig,
	strategy eval.Strategy,
	maxRetries int,
	queue <-chan Job,
) *WorkerPool {
	return &WorkerPool{
		client:     client,
		store:      st,
		metrics:    m,
		log:        log,
		evalCfg:    evalCfg,
		strategy:   strategy,
		maxRetries: maxRetries,
		queue:      queue,
	}
}

func (p *WorkerPool) Start(parent context.Context, workers int) {
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.loop(ctx)
	}
}

func (p *WorkerPool) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
}

func (p *WorkerPool) loop(ctx context.Context) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-p.queue:
			if !ok {
				return
			}
			p.process(ctx, job)
		}
	}
}

func (p *WorkerPool) process(ctx context.Context, job Job) {
	primaryText := ""
	if job.PrimaryResponse != nil {
		primaryText = job.PrimaryResponse.AssistantContent()
	}

	p.log.Info("shadow worker picked job",
		"request_id", job.RequestID,
		"primary_model", job.PrimaryModel,
		"candidate_model", job.CandidateModel,
		"primary_latency_ms", job.PrimaryLatencyMs,
		"primary_preview", prettylog.Truncate(primaryText, 80),
		"queue_wait_ms", time.Since(job.CreatedAt).Milliseconds(),
	)

	candReq := *job.Request
	candReq.Model = job.CandidateModel
	streamFalse := false
	candReq.Stream = &streamFalse

	var (
		result *inference.Result
		err    error
	)

	for attempt := 0; attempt <= p.maxRetries; attempt++ {
		p.log.Info("candidate inference attempt",
			"request_id", job.RequestID,
			"candidate_model", job.CandidateModel,
			"attempt", attempt+1,
			"max_attempts", p.maxRetries+1,
		)
		p.metrics.CandidateRequests.Inc()
		result, err = p.client.ChatCompletions(ctx, &candReq)
		if err == nil && result != nil && result.StatusCode >= 200 && result.StatusCode < 300 {
			break
		}
		p.log.Warn("candidate inference attempt failed",
			"request_id", job.RequestID,
			"attempt", attempt+1,
			"status", statusOrZero(result),
			"err", errString(err),
		)
		if attempt < p.maxRetries {
			time.Sleep(time.Duration(attempt+1) * 200 * time.Millisecond)
		}
	}

	rec := &store.EvalRecord{
		RequestID:        job.RequestID,
		CreatedAt:        job.CreatedAt,
		PrimaryModel:     job.PrimaryModel,
		CandidateModel:   job.CandidateModel,
		Request:          redact.RequestForStore(job.Request),
		PrimaryResponse:  job.PrimaryResponse,
		PrimaryRaw:       job.PrimaryRaw,
		PrimaryLatencyMs: job.PrimaryLatencyMs,
		PrimaryStatus:    job.PrimaryStatus,
		ShadowSampled:    true,
	}
	if job.PrimaryResponse != nil && job.PrimaryResponse.Usage != nil {
		rec.PromptTokens = job.PrimaryResponse.Usage.PromptTokens
		rec.CompletionTokens = job.PrimaryResponse.Usage.CompletionTokens
	}

	if err != nil || result == nil {
		p.metrics.CandidateErrors.Inc()
		rec.CandidateError = errString(err)
		if result != nil {
			rec.CandidateStatus = result.StatusCode
			rec.CandidateLatencyMs = result.Latency.Milliseconds()
			rec.CandidateRaw = json.RawMessage(result.Body)
		}
		p.persistAndLog(ctx, rec, nil)
		return
	}

	candidateText := ""
	if result.Response != nil {
		candidateText = result.Response.AssistantContent()
	}

	p.metrics.CandidateLatency.Observe(result.Latency.Seconds())
	rec.CandidateStatus = result.StatusCode
	rec.CandidateLatencyMs = result.Latency.Milliseconds()
	rec.CandidateRaw = json.RawMessage(result.Body)
	rec.CandidateResponse = result.Response

	p.log.Info("candidate inference completed",
		"request_id", job.RequestID,
		"candidate_model", job.CandidateModel,
		"status", result.StatusCode,
		"latency_ms", result.Latency.Milliseconds(),
		"finish_reason", candidateFinishReason(result.Response),
		"tokens", fmt.Sprintf("%d+%d", candidatePromptTokens(result.Response), candidateCompletionTokens(result.Response)),
		"candidate_preview", prettylog.Truncate(candidateText, 80),
		"primary_preview", prettylog.Truncate(primaryText, 80),
	)

	cmp := p.strategy.Evaluate(primaryText, candidateText)
	rec.Eval = &cmp
	p.metrics.EvalPairs.Inc()
	p.metrics.MatchTotal.WithLabelValues(string(cmp.MatchStatus)).Inc()

	p.persistAndLog(ctx, rec, &cmp)
}

func statusOrZero(r *inference.Result) int {
	if r == nil {
		return 0
	}
	return r.StatusCode
}

func candidateFinishReason(resp *llm.ChatCompletionResponse) string {
	if resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	return resp.Choices[0].FinishReason
}

func candidatePromptTokens(resp *llm.ChatCompletionResponse) int {
	if resp == nil || resp.Usage == nil {
		return 0
	}
	return resp.Usage.PromptTokens
}

func candidateCompletionTokens(resp *llm.ChatCompletionResponse) int {
	if resp == nil || resp.Usage == nil {
		return 0
	}
	return resp.Usage.CompletionTokens
}

func (p *WorkerPool) persistAndLog(ctx context.Context, rec *store.EvalRecord, cmp *eval.Result) {
	// Strategy 2 (optional): persist to Postgres when enabled. Strategy 1 does not require it.
	if err := p.store.SaveEval(ctx, rec); err != nil {
		p.log.Error("failed to persist eval record", "request_id", rec.RequestID, "err", err)
	}

	primaryOut := primaryTextFromRec(rec)
	candidateOut := ""
	matchStatus := "incomplete"
	strategy := p.evalCfg.Strategy
	var diffFields []string

	if cmp != nil {
		primaryOut = cmp.PrimaryRaw
		candidateOut = cmp.CandidateRaw
		matchStatus = string(cmp.MatchStatus)
		strategy = cmp.Strategy
		diffFields = cmp.DiffFields
	} else if rec.CandidateResponse != nil {
		candidateOut = rec.CandidateResponse.AssistantContent()
	}

	shouldPretty := false
	switch {
	case cmp == nil:
		shouldPretty = p.evalCfg.ShouldLogMismatches() || p.evalCfg.ShouldLogMatches()
		p.log.Warn("eval incomplete",
			"request_id", rec.RequestID,
			"candidate_error", rec.CandidateError,
			"primary_ms", rec.PrimaryLatencyMs,
			"candidate_ms", rec.CandidateLatencyMs,
		)
	case cmp.MatchStatus == eval.StatusMismatch:
		if !p.evalCfg.ShouldLogMismatches() {
			return
		}
		shouldPretty = true
		p.logAt(p.evalCfg.MismatchLogLevel, "eval mismatch",
			"request_id", rec.RequestID,
			"primary_ms", rec.PrimaryLatencyMs,
			"candidate_ms", rec.CandidateLatencyMs,
		)
	case cmp.MatchStatus == eval.StatusMatch:
		if !p.evalCfg.ShouldLogMatches() {
			return
		}
		shouldPretty = true
		p.logAt(p.evalCfg.MatchLogLevel, "eval match",
			"request_id", rec.RequestID,
			"primary_ms", rec.PrimaryLatencyMs,
			"candidate_ms", rec.CandidateLatencyMs,
		)
	default:
		shouldPretty = true
		p.log.Info("eval completed", "request_id", rec.RequestID, "match_status", matchStatus)
	}

	if shouldPretty && p.evalCfg.PrettyEnabled() {
		prettylog.EvalSummary{
			RequestID:          rec.RequestID,
			MatchStatus:        matchStatus,
			Strategy:           strategy,
			PrimaryModel:       rec.PrimaryModel,
			CandidateModel:     rec.CandidateModel,
			PrimaryLatencyMs:   rec.PrimaryLatencyMs,
			CandidateLatencyMs: rec.CandidateLatencyMs,
			PrimaryOutput:      primaryOut,
			CandidateOutput:    candidateOut,
			DiffFields:         diffFields,
			CandidateError:     rec.CandidateError,
		}.Write(os.Stdout)
	}
}

func (p *WorkerPool) logAt(level string, msg string, attrs ...any) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		p.log.Debug(msg, attrs...)
	case "warn", "warning":
		p.log.Warn(msg, attrs...)
	case "error":
		p.log.Error(msg, attrs...)
	default:
		p.log.Info(msg, attrs...)
	}
}

func primaryTextFromRec(rec *store.EvalRecord) string {
	if rec.PrimaryResponse != nil {
		return rec.PrimaryResponse.AssistantContent()
	}
	return ""
}

func errString(err error) string {
	if err == nil {
		return "unknown candidate error"
	}
	return err.Error()
}
