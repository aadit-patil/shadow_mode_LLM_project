# Shadow Mode LLM Evaluator

Go API gateway that **synchronously** proxies customer chat-completions traffic to a **primary** DigitalOcean Inference model, and **asynchronously** shadows the same request to a **candidate** model for evaluation.

Customer latency is never blocked by the candidate path.

## Architecture (worker pools)

```text
Client HTTP
   │
   ▼
Primary Pool (bounded queue + N workers)
   │  Submit waits for result  →  sync response to client
   │  queue full               →  HTTP 503 (backpressure)
   ▼
Shadow Pool (bounded queue + M workers)   ← only after client already got primary
   │  Enqueue non-blocking
   ▼
Eval Strategy (interface)  e.g. output_verification
```

| Pool | Sync for client? | Backpressure |
|------|------------------|--------------|
| `primary_pool` | Yes (handler waits on reply channel) | Queue full → reject with 503 |
| `shadow` | No (async after response) | Queue full → drop job + metric |

Eval strategies use the Strategy pattern (`eval.Strategy`). Configure with `eval.strategy` (currently `output_verification`). Add new strategies by implementing `Evaluate` and registering in `eval.Lookup`.


```bash
cd /workspaces/shadow-llm-evaluator

# Put keys in .env (gitignored) or export them:
#   PRIMARY_MODEL_ACCESS_KEY=doo_v1_...
#   CANDIDATE_MODEL_ACCESS_KEY=doo_v1_...

set -a && source .env && set +a
go run ./cmd/shadow-gateway -config configs/config.local.yaml
```

Gateway listens on `:8081` by default (`configs/config.local.yaml`).

### Sample client request

```bash
curl -s http://127.0.0.1:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [{"role": "user", "content": "What is the capital of France?"}],
    "max_tokens": 100
  }'
```

`model` in the body is overridden by `inference.primary_model` from YAML.

Full captured console output for the two scenarios below lives in [`sample_logs.log`](sample_logs.log).

---

## Example: MATCH (same model as primary + candidate)

**Config idea:** both sides `llama3.3-70b-instruct` (sanity check that eval can match).

```text
go run ./cmd/shadow-gateway -config configs/config.local.yaml
```

Startup:

```text
time=... level=INFO msg="strategy1 logging-only mode; postgres (strategy2) disabled"
time=... level=INFO msg="shadow gateway listening" addr=:8081
  primary_model=llama3.3-70b-instruct
  candidate_model=llama3.3-70b-instruct
  shadow_enabled=true
  log_format=pretty
  config=configs/config.local.yaml
```

After the curl above, progress logs then a pretty banner:

```text
time=... level=INFO msg="primary request received" ... user_prompt_preview="What is the capital of France?"
time=... level=INFO msg="primary inference completed" ... primary_preview="The capital of France is Paris."
time=... level=INFO msg="shadow job appended to queue" ...
time=... level=INFO msg="candidate inference completed" ... candidate_preview="The capital of France is Paris."
time=... level=INFO msg="eval match" ...

═════════════════════════ SHADOW EVAL · MATCH ══════════════════════════
  request_id:      87362012-bf7e-483d-8869-f4befe67ec44
  strategy:        output_verification
  match:           MATCH
─────────────────────────────── PRIMARY ────────────────────────────────
  model:           llama3.3-70b-instruct
  latency:         2007 ms
  ┌─ output
  │ The capital of France is Paris.
  └─
────────────────────────────── CANDIDATE ───────────────────────────────
  model:           llama3.3-70b-instruct
  latency:         1362 ms
  ┌─ output
  │ The capital of France is Paris.
  └─
════════════════════════════════════════════════════════════════════════
```

---

## Example: MISMATCH (llama primary + deepseek candidate)

**Default local config** (`configs/config.local.yaml`):

| Role | Model |
|------|--------|
| primary | `llama3.3-70b-instruct` |
| candidate | `deepseek-r1-distill-llama-70b` |

Startup:

```text
time=... level=INFO msg="shadow gateway listening" addr=:8081
  primary_model=llama3.3-70b-instruct
  candidate_model=deepseek-r1-distill-llama-70b
  shadow_enabled=true
```

Same France prompt → primary answers directly; candidate often returns long `reasoning_content` → **MISMATCH**:

```text
time=... level=INFO msg="primary inference completed" ... primary_preview="The capital of France is Paris."
time=... level=INFO msg="candidate inference completed" ... candidate_preview="Okay, so I need to figure out the capital of France..."
time=... level=WARN msg="eval mismatch" ...

════════════════════════ SHADOW EVAL · MISMATCH ════════════════════════
  request_id:      80d0219d-fa9d-4c70-9732-590e900d73fd
  strategy:        output_verification
  match:           MISMATCH
─────────────────────────────── PRIMARY ────────────────────────────────
  model:           llama3.3-70b-instruct
  latency:         1952 ms
  ┌─ output
  │ The capital of France is Paris.
  └─
────────────────────────────── CANDIDATE ───────────────────────────────
  model:           deepseek-r1-distill-llama-70b
  latency:         4821 ms
  ┌─ output
  │ Okay, so I need to figure out the capital of France. Hmm, I'm pretty
  │ sure I know this, but let me think through it to make sure I'm not
  │ making a mistake. ...
  └─
════════════════════════════════════════════════════════════════════════
```

Swap models anytime by editing YAML only (no code change). Comment/uncomment blocks in `configs/config.local.yaml`. Restart the process after edits.

---

## YAML configuration

| Key | Purpose |
|-----|---------|
| `inference.primary_bearer_token` | DO access key for primary |
| `inference.candidate_bearer_token` | DO access key for candidate (may differ) |
| `inference.primary_model` | Customer-facing model id |
| `inference.candidate_model` | Shadow model id |
| `shadow.enabled` | `false` = primary only (candidate not required) |

```yaml
inference:
  base_url: "https://inference.do-ai.run/v1"
  primary_bearer_token: "${PRIMARY_MODEL_ACCESS_KEY}"
  candidate_bearer_token: "${CANDIDATE_MODEL_ACCESS_KEY}"
  primary_model: "llama3.3-70b-instruct"
  candidate_model: "deepseek-r1-distill-llama-70b"
```

Reasoning models may return `content: null` and fill `reasoning_content`. Eval uses `content` when present, else `reasoning_content`.

See [`configs/config.example.yaml`](configs/config.example.yaml) and [`configs/config.local.yaml`](configs/config.local.yaml).

## Eval strategies

### Strategy 1 (current) — output verification + logs

- Normalize outputs (trim; canonical JSON when parseable).
- Log **match and mismatch** (pretty banners when `eval.pretty: true`).
- Prometheus counters always update.
- **Postgres not required.**

```yaml
logging:
  format: "pretty"   # or "json"

eval:
  strategy: "output_verification"
  log_enabled: true
  log_matches: true
  log_mismatches: true
  match_log_level: "info"
  mismatch_log_level: "warn"
  pretty: true
```

### Strategy 2 (later) — Postgres

Set `postgres.enabled: true` when durable eval storage is needed.

## API

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/v1/chat/completions` | Sync primary + async shadow |
| `GET` | `/v1/evals/{request_id}` | Fetch stored eval (when Postgres on) |
| `GET` | `/metrics` | Prometheus |
| `GET` | `/healthz` | Liveness |
| `GET` | `/readyz` | Readiness |

## Prometheus (v1)

- `shadow_primary_requests_total` / `shadow_candidate_requests_total`
- `shadow_primary_latency_seconds` / `shadow_candidate_latency_seconds`
- `shadow_dropped_total` / `shadow_candidate_errors_total`
- `shadow_eval_pairs_total`
- `shadow_match_total{result="match\|mismatch"}`

```promql
rate(shadow_match_total{result="match"}[5m])
/
rate(shadow_eval_pairs_total[5m])
```

## Tests

```bash
go test ./...
```

## CI/CD (GitHub Actions)

On every **push** and **pull request**, [`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs:

1. **Unit tests** — `go vet` + `go test ./... -race`
2. **Docker image** — builds `shadow-gateway` after tests pass  
   - On **push**: pushes to `ghcr.io/<owner>/shadow-gateway` tagged with branch name and short commit SHA (`sha-…`)  
   - On **PR**: builds only (no registry push)

Image example:

```text
ghcr.io/<your-org-or-user>/shadow-gateway:sha-abc1234
ghcr.io/<your-org-or-user>/shadow-gateway:main   # latest on default branch also tagged :latest
```

After the first successful push, make the GHCR package public (or grant pull access) under GitHub → Packages if others need to pull it.

## Sample logs reference

See [`sample_logs.log`](sample_logs.log) for the full MATCH and MISMATCH console captures used in the examples above.

