package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/api"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/config"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/eval"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/inference"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/primary"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/shadow"
	"github.com/shadow-llm-evaluator/shadow-gateway/internal/store"
)

func main() {
	configPath := flag.String("config", "configs/config.yaml", "path to YAML config")
	flag.Parse()

	bootstrap := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load(*configPath)
	if err != nil {
		bootstrap.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	log := newLogger(cfg.Logging.Format)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var st store.Store
	if cfg.Postgres.Enabled {
		pg, err := store.NewPostgres(ctx, cfg.Postgres.DSN)
		if err != nil {
			log.Error("postgres unavailable", "err", err)
			os.Exit(1)
		}
		st = pg
		defer st.Close()
		log.Info("postgres connected")
	} else {
		st = store.NopStore{}
		log.Info("strategy1 logging-only mode; postgres (strategy2) disabled")
	}

	evalStrategy, err := eval.Lookup(cfg.Eval.Strategy)
	if err != nil {
		log.Error("eval strategy", "err", err)
		os.Exit(1)
	}
	log.Info("eval strategy loaded", "strategy", evalStrategy.Name())

	m := metrics.New()

	primaryClient := inference.NewClient(
		cfg.Inference.BaseURL,
		cfg.Inference.PrimaryToken(),
		time.Duration(cfg.Inference.PrimaryTimeoutMs)*time.Millisecond,
	)
	candidateClient := inference.NewClient(
		cfg.Inference.BaseURL,
		cfg.Inference.CandidateToken(),
		time.Duration(cfg.Inference.CandidateTimeoutMs)*time.Millisecond,
	)

	// Primary pool: client requests first, with fail-fast backpressure when full.
	primaryPool := primary.NewPool(primaryClient, m, log, cfg.PrimaryPool.QueueSize)
	primaryPool.Start(ctx, cfg.PrimaryPool.Workers)
	defer primaryPool.Stop()

	// Shadow pool: async candidate + eval after client already got primary response.
	dispatcher := shadow.NewDispatcher(cfg.Shadow.Enabled, cfg.Shadow.SampleRate, cfg.Shadow.QueueSize, m, log)
	workers := shadow.NewWorkerPool(
		candidateClient, st, m, log, cfg.Eval, evalStrategy, cfg.Shadow.MaxRetries, dispatcher.Queue(),
	)
	workers.Start(ctx, cfg.Shadow.Workers)
	defer workers.Stop()

	h := api.NewHandler(cfg, primaryPool, dispatcher, st, m, log)
	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("shadow gateway listening",
			"addr", cfg.Server.Addr,
			"primary_model", cfg.Inference.PrimaryModel,
			"candidate_model", cfg.Inference.CandidateModel,
			"shadow_enabled", cfg.Shadow.Enabled,
			"primary_pool_workers", cfg.PrimaryPool.Workers,
			"primary_pool_queue", cfg.PrimaryPool.QueueSize,
			"eval_strategy", evalStrategy.Name(),
			"log_format", cfg.Logging.Format,
			"config", *configPath,
		)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func newLogger(format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	default:
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
}
