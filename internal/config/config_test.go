package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
server:
  addr: ":9090"
inference:
  base_url: "https://inference.do-ai.run/v1"
  primary_bearer_token: "primary-token"
  candidate_bearer_token: "candidate-token"
  primary_model: "llama3.3-70b-instruct"
  candidate_model: "deepseek-r1-distill-llama-70b"
shadow:
  enabled: true
  sample_rate: 0.5
postgres:
  enabled: false
eval:
  strategy: output_verification
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Inference.PrimaryToken() != "primary-token" {
		t.Fatalf("primary token: got %q", cfg.Inference.PrimaryToken())
	}
	if cfg.Inference.CandidateToken() != "candidate-token" {
		t.Fatalf("candidate token: got %q", cfg.Inference.CandidateToken())
	}
	if cfg.Inference.PrimaryModel != "llama3.3-70b-instruct" {
		t.Fatalf("primary model: got %q", cfg.Inference.PrimaryModel)
	}
	if cfg.Inference.CandidateModel != "deepseek-r1-distill-llama-70b" {
		t.Fatalf("candidate model: got %q", cfg.Inference.CandidateModel)
	}
}

func TestLoadExpandsEnv(t *testing.T) {
	t.Setenv("PRIMARY_MODEL_ACCESS_KEY", "from-env-primary")
	t.Setenv("CANDIDATE_MODEL_ACCESS_KEY", "from-env-candidate")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
inference:
  primary_bearer_token: "${PRIMARY_MODEL_ACCESS_KEY}"
  candidate_bearer_token: "${CANDIDATE_MODEL_ACCESS_KEY}"
  primary_model: "p"
  candidate_model: "c"
postgres:
  enabled: false
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Inference.PrimaryToken() != "from-env-primary" {
		t.Fatalf("expected env expansion, got %q", cfg.Inference.PrimaryToken())
	}
	if cfg.Inference.CandidateToken() != "from-env-candidate" {
		t.Fatalf("expected env expansion, got %q", cfg.Inference.CandidateToken())
	}
}

func TestShadowDisabledSkipsCandidate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
inference:
  primary_bearer_token: "primary-token"
  primary_model: "llama3.3-70b-instruct"
shadow:
  enabled: false
postgres:
  enabled: false
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Shadow.Enabled {
		t.Fatal("expected shadow disabled")
	}
}

func TestSharedBearerFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
inference:
  bearer_token: "shared"
  primary_model: "p"
  candidate_model: "c"
shadow:
  enabled: true
postgres:
  enabled: false
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Inference.PrimaryToken() != "shared" || cfg.Inference.CandidateToken() != "shared" {
		t.Fatalf("fallback failed: %+v", cfg.Inference)
	}
}

