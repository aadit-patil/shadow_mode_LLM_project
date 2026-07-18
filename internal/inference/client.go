package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shadow-llm-evaluator/shadow-gateway/internal/llm"
)

type Client struct {
	baseURL     string
	bearerToken string
	httpClient  *http.Client
}

func NewClient(baseURL, bearerToken string, timeout time.Duration) *Client {
	return &Client{
		baseURL:     strings.TrimRight(baseURL, "/"),
		bearerToken: bearerToken,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

type Result struct {
	StatusCode int
	Body       []byte
	Response   *llm.ChatCompletionResponse
	Latency    time.Duration
}

func (c *Client) ChatCompletions(ctx context.Context, req *llm.ChatCompletionRequest) (*Result, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.bearerToken)

	start := time.Now()
	resp, err := c.httpClient.Do(httpReq)
	latency := time.Since(start)
	if err != nil {
		return &Result{Latency: latency}, fmt.Errorf("inference request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return &Result{StatusCode: resp.StatusCode, Latency: latency}, fmt.Errorf("read response: %w", err)
	}

	result := &Result{
		StatusCode: resp.StatusCode,
		Body:       body,
		Latency:    latency,
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var parsed llm.ChatCompletionResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return result, fmt.Errorf("decode response: %w", err)
		}
		result.Response = &parsed
	}

	return result, nil
}
