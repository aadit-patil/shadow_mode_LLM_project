package eval

import "testing"

func TestLookupOutputVerification(t *testing.T) {
	s, err := Lookup("output_verification")
	if err != nil {
		t.Fatal(err)
	}
	if s.Name() != StrategyOutputVerification {
		t.Fatalf("name=%q", s.Name())
	}
	res := s.Evaluate("hello", "hello")
	if res.MatchStatus != StatusMatch {
		t.Fatalf("status=%s", res.MatchStatus)
	}
}

func TestLookupUnknown(t *testing.T) {
	_, err := Lookup("llm_judge")
	if err == nil {
		t.Fatal("expected error for unknown strategy")
	}
}
