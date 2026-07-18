package eval

import (
	"fmt"
	"strings"
)

// Strategy evaluates primary vs candidate text (Strategy pattern).
// Add new strategies by implementing this interface and registering in Lookup.
type Strategy interface {
	Name() string
	Evaluate(primaryRaw, candidateRaw string) Result
}

// Lookup returns a strategy by config name.
func Lookup(name string) (Strategy, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", StrategyOutputVerification:
		return OutputVerification{}, nil
	// Future:
	// case "semantic_similarity":
	// case "llm_judge":
	default:
		return nil, fmt.Errorf("unknown eval strategy %q (supported: %s)", name, StrategyOutputVerification)
	}
}

// MustLookup panics on unknown strategy (startup only).
func MustLookup(name string) Strategy {
	s, err := Lookup(name)
	if err != nil {
		panic(err)
	}
	return s
}
