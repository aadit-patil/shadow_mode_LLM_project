package prettylog

import (
	"strings"
	"testing"
)

func TestTruncate(t *testing.T) {
	if got := Truncate("hello", 10); got != "hello" {
		t.Fatalf("got %q", got)
	}
	if got := Truncate("abcdefghij", 5); got != "abcde…" {
		t.Fatalf("got %q", got)
	}
}

func TestEvalSummaryContainsSides(t *testing.T) {
	var b strings.Builder
	EvalSummary{
		RequestID:        "req-1",
		MatchStatus:      "mismatch",
		Strategy:         "output_verification",
		PrimaryModel:     "primary",
		CandidateModel:   "candidate",
		PrimaryLatencyMs: 10,
		CandidateLatencyMs: 20,
		PrimaryOutput:    "Paris",
		CandidateOutput:  "Maybe Paris?",
	}.Write(&b)
	out := b.String()
	for _, want := range []string{"MISMATCH", "PRIMARY", "CANDIDATE", "Paris", "Maybe Paris?", "req-1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}
