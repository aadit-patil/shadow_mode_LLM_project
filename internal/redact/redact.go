package redact

import "github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"

// RequestForStore returns a copy safe to persist (no secrets in body by design).
func RequestForStore(req *llm.ChatCompletionRequest) *llm.ChatCompletionRequest {
	if req == nil {
		return nil
	}
	cp := *req
	return &cp
}

func Headers(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		switch k {
		case "Authorization", "authorization", "X-Api-Key", "x-api-key":
			out[k] = "[REDACTED]"
		default:
			out[k] = v
		}
	}
	return out
}
