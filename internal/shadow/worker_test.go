package shadow

import (
	"log/slog"
	"os"
	"testing"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/metrics"
)

func TestEnqueueNonBlockingDrop(t *testing.T) {
	m := metrics.New()
	d := NewDispatcher(true, 1.0, 1, m, slog.New(slog.NewTextHandler(os.Stderr, nil)))

	if !d.Enqueue(Job{RequestID: "a"}) {
		t.Fatal("first enqueue should succeed")
	}
	// Queue full — must not block; should drop.
	if d.Enqueue(Job{RequestID: "b"}) {
		t.Fatal("second enqueue should drop when queue size is 1")
	}
}

func TestEnqueueDisabled(t *testing.T) {
	m := metrics.New()
	d := NewDispatcher(false, 1.0, 8, m, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if d.Enqueue(Job{RequestID: "x"}) {
		t.Fatal("disabled dispatcher must not enqueue")
	}
}
