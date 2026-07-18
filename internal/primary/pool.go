package primary

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/inference"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
)

var (
	// ErrQueueFull is returned when the primary pool cannot accept more work (backpressure).
	ErrQueueFull = errors.New("primary worker queue full")
)

// Job is work submitted by the HTTP handler. The handler waits on Reply.
type Job struct {
	Ctx       context.Context
	RequestID string
	Request   *llm.ChatCompletionRequest
	Enqueued  time.Time
	Reply     chan Result
}

// Result is delivered back to the waiting HTTP handler.
type Result struct {
	Inference *inference.Result
	Err       error
}

// Pool runs primary LLM calls on a fixed worker set with a bounded queue.
// Submit waits for the reply so the client still gets a synchronous HTTP response.
// Backpressure: if the queue is full, Submit returns ErrQueueFull immediately.
type Pool struct {
	client  *inference.Client
	metrics *metrics.Metrics
	log     *slog.Logger
	queue   chan Job
	wg      sync.WaitGroup
	cancel  context.CancelFunc
}

func NewPool(client *inference.Client, m *metrics.Metrics, log *slog.Logger, queueSize int) *Pool {
	if queueSize <= 0 {
		queueSize = 64
	}
	return &Pool{
		client:  client,
		metrics: m,
		log:     log,
		queue:   make(chan Job, queueSize),
	}
}

func (p *Pool) Start(parent context.Context, workers int) {
	if workers <= 0 {
		workers = 4
	}
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.loop(ctx, i)
	}
	p.log.Info("primary worker pool started", "workers", workers, "queue_cap", cap(p.queue))
}

func (p *Pool) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
}

// Submit enqueues a primary job and waits for the worker result.
func (p *Pool) Submit(ctx context.Context, requestID string, req *llm.ChatCompletionRequest) (*inference.Result, error) {
	reply := make(chan Result, 1)
	job := Job{
		Ctx:       ctx,
		RequestID: requestID,
		Request:   req,
		Enqueued:  time.Now(),
		Reply:     reply,
	}

	select {
	case p.queue <- job:
		p.log.Info("primary job appended to queue",
			"request_id", requestID,
			"queue", fmt.Sprintf("%d/%d", len(p.queue), cap(p.queue)),
			"model", req.Model,
		)
	default:
		p.metrics.PrimaryQueueFull.Inc()
		p.log.Warn("primary queue full — rejecting client request (backpressure)",
			"request_id", requestID,
			"queue_cap", cap(p.queue),
		)
		return nil, ErrQueueFull
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-reply:
		return res.Inference, res.Err
	}
}

func (p *Pool) loop(ctx context.Context, workerID int) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-p.queue:
			if !ok {
				return
			}
			p.process(workerID, job)
		}
	}
}

func (p *Pool) process(workerID int, job Job) {
	p.log.Info("primary worker picked job",
		"request_id", job.RequestID,
		"worker_id", workerID,
		"model", job.Request.Model,
		"queue_wait_ms", time.Since(job.Enqueued).Milliseconds(),
	)

	callCtx := job.Ctx
	if callCtx == nil {
		callCtx = context.Background()
	}

	p.metrics.PrimaryRequests.Inc()
	inf, err := p.client.ChatCompletions(callCtx, job.Request)
	if err != nil {
		p.log.Error("primary worker inference failed",
			"request_id", job.RequestID,
			"worker_id", workerID,
			"err", err,
		)
		p.reply(job, Result{Err: err})
		return
	}
	p.metrics.PrimaryLatency.Observe(inf.Latency.Seconds())
	p.reply(job, Result{Inference: inf})
}

func (p *Pool) reply(job Job, res Result) {
	select {
	case job.Reply <- res:
	case <-job.Ctx.Done():
		// Caller already left; drop result.
	}
}
