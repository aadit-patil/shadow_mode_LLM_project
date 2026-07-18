package eval

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
)

const StrategyOutputVerification = "output_verification"

type MatchStatus string

const (
	StatusMatch    MatchStatus = "match"
	StatusMismatch MatchStatus = "mismatch"
	StatusSkipped  MatchStatus = "skipped"
)

type Result struct {
	Strategy      string          `json:"strategy"`
	MatchStatus   MatchStatus     `json:"match_status"`
	PrimaryRaw    string          `json:"primary_raw"`
	CandidateRaw  string          `json:"candidate_raw"`
	PrimaryJSON   json.RawMessage `json:"primary_json,omitempty"`
	CandidateJSON json.RawMessage `json:"candidate_json,omitempty"`
	DiffFields    []string        `json:"diff_fields,omitempty"`
	PrimaryNorm   string          `json:"primary_norm,omitempty"`
	CandidateNorm string          `json:"candidate_norm,omitempty"`
}

// OutputVerification is Strategy 1: normalized string / canonical JSON equality.
type OutputVerification struct{}

func (OutputVerification) Name() string { return StrategyOutputVerification }

func (OutputVerification) Evaluate(primaryRaw, candidateRaw string) Result {
	return compareOutputVerification(primaryRaw, candidateRaw)
}

// Compare keeps a convenience wrapper for tests / callers (delegates to OutputVerification).
func Compare(primaryRaw, candidateRaw string) Result {
	return OutputVerification{}.Evaluate(primaryRaw, candidateRaw)
}

func compareOutputVerification(primaryRaw, candidateRaw string) Result {
	pNorm, pJSON, pOK := normalize(primaryRaw)
	cNorm, cJSON, cOK := normalize(candidateRaw)

	res := Result{
		Strategy:      StrategyOutputVerification,
		PrimaryRaw:    primaryRaw,
		CandidateRaw:  candidateRaw,
		PrimaryNorm:   pNorm,
		CandidateNorm: cNorm,
	}
	if pOK {
		res.PrimaryJSON = pJSON
	}
	if cOK {
		res.CandidateJSON = cJSON
	}

	if pNorm == cNorm {
		res.MatchStatus = StatusMatch
		return res
	}

	res.MatchStatus = StatusMismatch
	if pOK && cOK {
		res.DiffFields = jsonDiffFields(pJSON, cJSON)
	}
	return res
}

func normalize(raw string) (norm string, canonical json.RawMessage, isJSON bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, false
	}

	unfenced := stripCodeFence(trimmed)

	var v any
	dec := json.NewDecoder(bytes.NewReader([]byte(unfenced)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return trimmed, nil, false
	}
	if dec.More() {
		return trimmed, nil, false
	}

	canonicalBytes, err := json.Marshal(v)
	if err != nil {
		return trimmed, nil, false
	}
	return string(canonicalBytes), json.RawMessage(canonicalBytes), true
}

func stripCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) < 2 {
		return s
	}
	end := len(lines)
	if strings.TrimSpace(lines[end-1]) == "```" {
		end--
	}
	return strings.TrimSpace(strings.Join(lines[1:end], "\n"))
}

func jsonDiffFields(a, b json.RawMessage) []string {
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		return nil
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		return nil
	}
	am, aOK := av.(map[string]any)
	bm, bOK := bv.(map[string]any)
	if !aOK || !bOK {
		if !reflect.DeepEqual(av, bv) {
			return []string{"$"}
		}
		return nil
	}

	seen := map[string]struct{}{}
	var diffs []string
	for k, va := range am {
		seen[k] = struct{}{}
		if vb, ok := bm[k]; !ok || !reflect.DeepEqual(va, vb) {
			diffs = append(diffs, k)
		}
	}
	for k := range bm {
		if _, ok := seen[k]; !ok {
			diffs = append(diffs, k)
		}
	}
	return diffs
}
