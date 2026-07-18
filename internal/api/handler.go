package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/config"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/prettylog"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/primary"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/shadow"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/store"
)

type Handler struct {
	cfg          *config.Config
	primaryPool  *primary.Pool
	dispatcher   *shadow.Dispatcher
	store        store.Store
	metrics      *metrics.Metrics
	log          *slog.Logger
}

func NewHandler(
	cfg *config.Config,
	primaryPool *primary.Pool,
	dispatcher *shadow.Dispatcher,
	st store.Store,
	m *metrics.Metrics,
	log *slog.Logger,
) *Handler {
	return &Handler{
		cfg:         cfg,
		primaryPool: primaryPool,
		dispatcher:  dispatcher,
		store:       st,
		metrics:     m,
		log:         log,
	}
}

func (h *Handler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(time.Duration(h.cfg.Inference.PrimaryTimeoutMs)*time.Millisecond + 5*time.Second))

	r.Get("/healthz", h.healthz)
	r.Get("/readyz", h.readyz)
	r.Handle("/metrics", metrics.Handler())
	r.Post("/v1/chat/completions", h.chatCompletions)
	r.Get("/v1/evals/{requestID}", h.getEval)
	return r
}

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) readyz(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (h *Handler) chatCompletions(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read body"})
		return
	}

	var req llm.ChatCompletionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	if len(req.Messages) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "messages is required"})
		return
	}
	if req.IsStream() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "streaming is not supported in v1; set stream=false"})
		return
	}

	req.Model = h.cfg.Inference.PrimaryModel
	requestID := uuid.NewString()

	h.log.Info("primary request received",
		"request_id", requestID,
		"primary_model", req.Model,
		"candidate_model", h.cfg.Inference.CandidateModel,
		"message_count", len(req.Messages),
		"max_tokens", intPtrValue(req.MaxTokens),
		"max_completion_tokens", intPtrValue(req.MaxCompletionTokens),
		"user_prompt_preview", firstUserPromptPreview(req.Messages, 120),
	)

	// Primary path: submit to worker pool (sync wait for client). Backpressure → 503.
	result, err := h.primaryPool.Submit(r.Context(), requestID, &req)
	if errors.Is(err, primary.ErrQueueFull) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error":      "primary worker queue full — try again later",
			"request_id": requestID,
		})
		return
	}
	if err != nil {
		h.log.Error("primary inference failed",
			"request_id", requestID,
			"primary_model", req.Model,
			"err", err,
		)
		writeJSON(w, http.StatusBadGateway, map[string]string{
			"error":      "primary inference failed",
			"request_id": requestID,
		})
		return
	}

	primaryText := ""
	if result.Response != nil {
		primaryText = result.Response.AssistantContent()
	}
	h.log.Info("primary inference completed",
		"request_id", requestID,
		"primary_model", h.cfg.Inference.PrimaryModel,
		"status", result.StatusCode,
		"latency_ms", result.Latency.Milliseconds(),
		"finish_reason", finishReason(result.Response),
		"tokens", fmt.Sprintf("%d+%d", usagePrompt(result.Response), usageCompletion(result.Response)),
		"primary_preview", prettylog.Truncate(primaryText, 100),
	)

	// Always return primary response to the client first.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", requestID)
	w.Header().Set("X-Shadow-Primary-Model", h.cfg.Inference.PrimaryModel)
	w.WriteHeader(result.StatusCode)
	_, _ = w.Write(result.Body)

	if result.StatusCode < 200 || result.StatusCode >= 300 || result.Response == nil {
		h.log.Warn("primary returned non-success; skipping shadow enqueue",
			"request_id", requestID,
			"status", result.StatusCode,
		)
		return
	}

	// Shadow path: async, non-blocking — never delays the client response already sent.
	job := shadow.Job{
		RequestID:        requestID,
		Request:          &req,
		PrimaryModel:     h.cfg.Inference.PrimaryModel,
		CandidateModel:   h.cfg.Inference.CandidateModel,
		PrimaryResponse:  result.Response,
		PrimaryRaw:       json.RawMessage(result.Body),
		PrimaryStatus:    result.StatusCode,
		PrimaryLatencyMs: result.Latency.Milliseconds(),
		CreatedAt:        time.Now().UTC(),
	}
	enqueued := h.dispatcher.Enqueue(job)
	h.log.Info("shadow job enqueue attempted",
		"request_id", requestID,
		"enqueued", enqueued,
		"candidate_model", job.CandidateModel,
		"primary_ms", job.PrimaryLatencyMs,
	)
}

func (h *Handler) getEval(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "requestID")
	rec, err := h.store.GetEval(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "eval not found", "request_id": id})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func firstUserPromptPreview(messages []llm.Message, max int) string {
	for _, m := range messages {
		if m.Role != "user" || m.Content == nil {
			continue
		}
		s := *m.Content
		if len(s) <= max {
			return s
		}
		return s[:max] + "..."
	}
	return ""
}

func finishReason(resp *llm.ChatCompletionResponse) string {
	if resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	return resp.Choices[0].FinishReason
}

func usagePrompt(resp *llm.ChatCompletionResponse) int {
	if resp == nil || resp.Usage == nil {
		return 0
	}
	return resp.Usage.PromptTokens
}

func usageCompletion(resp *llm.ChatCompletionResponse) int {
	if resp == nil || resp.Usage == nil {
		return 0
	}
	return resp.Usage.CompletionTokens
}

func intPtrValue(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
