package metrics

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	PrimaryRequests   prometheus.Counter
	PrimaryQueueFull  prometheus.Counter
	CandidateRequests prometheus.Counter
	PrimaryLatency    prometheus.Histogram
	CandidateLatency  prometheus.Histogram
	ShadowDropped     prometheus.Counter
	CandidateErrors   prometheus.Counter
	EvalPairs         prometheus.Counter
	MatchTotal        *prometheus.CounterVec
}

var (
	global     *Metrics
	globalOnce sync.Once
)

func New() *Metrics {
	globalOnce.Do(func() {
		global = &Metrics{
			PrimaryRequests: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_primary_requests_total",
				Help: "Total primary inference requests",
			}),
			PrimaryQueueFull: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_primary_queue_full_total",
				Help: "Client requests rejected because primary worker queue was full (backpressure)",
			}),
			CandidateRequests: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_candidate_requests_total",
				Help: "Total candidate (shadow) inference requests",
			}),
			PrimaryLatency: promauto.NewHistogram(prometheus.HistogramOpts{
				Name:    "shadow_primary_latency_seconds",
				Help:    "Primary inference latency in seconds",
				Buckets: prometheus.DefBuckets,
			}),
			CandidateLatency: promauto.NewHistogram(prometheus.HistogramOpts{
				Name:    "shadow_candidate_latency_seconds",
				Help:    "Candidate inference latency in seconds",
				Buckets: prometheus.DefBuckets,
			}),
			ShadowDropped: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_dropped_total",
				Help: "Shadow jobs dropped because the queue was full",
			}),
			CandidateErrors: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_candidate_errors_total",
				Help: "Candidate inference failures",
			}),
			EvalPairs: promauto.NewCounter(prometheus.CounterOpts{
				Name: "shadow_eval_pairs_total",
				Help: "Completed primary+candidate eval pairs",
			}),
			MatchTotal: promauto.NewCounterVec(prometheus.CounterOpts{
				Name: "shadow_match_total",
				Help: "Output verification match outcomes",
			}, []string{"result"}),
		}
	})
	return global
}

func Handler() http.Handler {
	return promhttp.Handler()
}
