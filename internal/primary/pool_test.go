package primary

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
)

func TestSubmitQueueFullBackpressure(t *testing.T) {
	m := metrics.New()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	// queue size 1, zero workers → first job sits in queue, second must fail
	p := NewPool(nil, m, log, 1)
	// don't start workers

	ctx := context.Background()
	req := &llm.ChatCompletionRequest{Model: "m"}
	reply := make(chan Result, 1)
	job := Job{Ctx: ctx, RequestID: "a", Request: req, Enqueued: time.Now(), Reply: reply}

	select {
	case p.queue <- job:
	default:
		t.Fatal("expected first enqueue to succeed")
	}

	_, err := p.Submit(ctx, "b", req)
	if err != ErrQueueFull {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
}
