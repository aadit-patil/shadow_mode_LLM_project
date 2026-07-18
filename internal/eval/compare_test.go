package eval

import (
	"testing"
)

func TestCompare_ExactTextMatch(t *testing.T) {
	res := Compare("  hello  ", "hello")
	if res.MatchStatus != StatusMatch {
		t.Fatalf("expected match, got %s", res.MatchStatus)
	}
}

func TestCompare_JSONCanonicalMatch(t *testing.T) {
	primary := `{"answer":"Lisbon","confidence":0.9}`
	candidate := `{
  "confidence": 0.9,
  "answer": "Lisbon"
}`
	res := Compare(primary, candidate)
	if res.MatchStatus != StatusMatch {
		t.Fatalf("expected match, got %s normP=%s normC=%s", res.MatchStatus, res.PrimaryNorm, res.CandidateNorm)
	}
	if len(res.PrimaryJSON) == 0 || len(res.CandidateJSON) == 0 {
		t.Fatal("expected extracted JSON on both sides")
	}
}

func TestCompare_MismatchLogsJSON(t *testing.T) {
	primary := `{"answer":"Lisbon","confidence":0.9}`
	candidate := `{"answer":"Porto","confidence":0.7}`
	res := Compare(primary, candidate)
	if res.MatchStatus != StatusMismatch {
		t.Fatalf("expected mismatch, got %s", res.MatchStatus)
	}
	if len(res.DiffFields) == 0 {
		t.Fatal("expected diff fields")
	}
	if string(res.PrimaryJSON) == "" || string(res.CandidateJSON) == "" {
		t.Fatal("expected JSON payloads extracted for mismatch logging")
	}
}

func TestCompare_CodeFenceJSON(t *testing.T) {
	primary := "```json\n{\"a\":1}\n```"
	candidate := `{"a":1}`
	res := Compare(primary, candidate)
	if res.MatchStatus != StatusMatch {
		t.Fatalf("expected match for fenced JSON, got %s", res.MatchStatus)
	}
}

func TestCompare_JSONVsTextMismatch(t *testing.T) {
	res := Compare(`{"a":1}`, `not json`)
	if res.MatchStatus != StatusMismatch {
		t.Fatalf("expected mismatch, got %s", res.MatchStatus)
	}
}
