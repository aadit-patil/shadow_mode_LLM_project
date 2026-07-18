package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

const primaryDOResponse = `{
  "choices":[{
    "finish_reason":"stop",
    "index":0,
    "logprobs":null,
    "message":{
      "content":"The capital of France is Paris.",
      "reasoning_content":null,
      "refusal":null,
      "role":"assistant"
    }
  }],
  "created":1784351204,
  "id":"chatcmpl-e8fb2b44-4ee3-4118-a744-875aba8c3989",
  "model":"llama3.3-70b-instruct",
  "object":"chat.completion",
  "usage":{
    "cache_created_input_tokens":0,
    "cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":0},
    "cache_read_input_tokens":0,
    "completion_tokens":8,
    "prompt_tokens":42,
    "speed":null,
    "total_tokens":50
  }
}`

const candidateDOResponse = `{
  "choices":[{
    "finish_reason":"length",
    "index":0,
    "logprobs":null,
    "message":{
      "content":null,
      "reasoning_content":"Okay, so I need to figure out the capital of France. Hmm, where do I start?",
      "refusal":null,
      "role":"assistant"
    }
  }],
  "created":1784351529,
  "id":"chatcmpl-07b53cd0-014b-460a-8c9b-c970bb8a6464",
  "model":"deepseek-r1-distill-llama-70b",
  "object":"chat.completion",
  "usage":{
    "cache_created_input_tokens":0,
    "cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":0},
    "cache_read_input_tokens":0,
    "completion_tokens":100,
    "prompt_tokens":12,
    "speed":null,
    "total_tokens":112
  }
}`

const clientRequest = `{
  "model": "llama3.3-70b-instruct",
  "messages": [
    {
      "role": "user",
      "content": "What is the capital of France?"
    }
  ],
  "max_tokens": 100
}`

func TestParsePrimaryDOResponse(t *testing.T) {
	var resp ChatCompletionResponse
	if err := json.Unmarshal([]byte(primaryDOResponse), &resp); err != nil {
		t.Fatalf("unmarshal primary: %v", err)
	}
	if resp.Model != "llama3.3-70b-instruct" {
		t.Fatalf("model: %q", resp.Model)
	}
	if resp.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish_reason: %q", resp.Choices[0].FinishReason)
	}
	if got := resp.AssistantContent(); got != "The capital of France is Paris." {
		t.Fatalf("assistant content: %q", got)
	}
	if resp.Usage == nil || resp.Usage.TotalTokens != 50 {
		t.Fatalf("usage: %+v", resp.Usage)
	}
}

func TestParseCandidateDOResponse_NullContentUsesReasoning(t *testing.T) {
	var resp ChatCompletionResponse
	if err := json.Unmarshal([]byte(candidateDOResponse), &resp); err != nil {
		t.Fatalf("unmarshal candidate: %v", err)
	}
	if resp.Model != "deepseek-r1-distill-llama-70b" {
		t.Fatalf("model: %q", resp.Model)
	}
	if resp.Choices[0].Message.Content != nil {
		t.Fatalf("expected content=null, got %#v", resp.Choices[0].Message.Content)
	}
	if resp.Choices[0].FinishReason != "length" {
		t.Fatalf("finish_reason: %q", resp.Choices[0].FinishReason)
	}
	got := resp.AssistantContent()
	if !strings.Contains(got, "capital of France") {
		t.Fatalf("expected reasoning fallback, got %q", got)
	}
}

func TestParseClientRequest_MaxTokens(t *testing.T) {
	var req ChatCompletionRequest
	if err := json.Unmarshal([]byte(clientRequest), &req); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	if req.Model != "llama3.3-70b-instruct" {
		t.Fatalf("model: %q", req.Model)
	}
	if req.MaxTokens == nil || *req.MaxTokens != 100 {
		t.Fatalf("max_tokens: %#v", req.MaxTokens)
	}
	if len(req.Messages) != 1 || req.Messages[0].Content == nil {
		t.Fatalf("messages: %+v", req.Messages)
	}
	if *req.Messages[0].Content != "What is the capital of France?" {
		t.Fatalf("content: %q", *req.Messages[0].Content)
	}
}
