<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img src="docs/images/logo-light.svg" alt="llmgw" width="380">
  </picture>
</p>

<p align="center">
  <b>One OpenAI-compatible endpoint in front of all your LLM providers.</b><br>
  Fallback, caching, rate limits, cost tracking and metrics, in a single Go binary.
</p>

<p align="center">
  <a href="https://github.com/HIMMIREDA/llmgw/actions/workflows/ci.yml"><img src="https://github.com/HIMMIREDA/llmgw/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/HIMMIREDA/llmgw" alt="Go version">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT license"></a>
</p>

---

Your apps talk to llmgw with the OpenAI API they already use. llmgw picks the provider, moves on to the next one when it fails, and records what every client spends. Provider keys stay on the gateway, and each app gets its own key.

## Features

- **OpenAI-compatible API**: `POST /v1/chat/completions`, including streaming, tools and image inputs.
- **Providers**: Anthropic (requests and responses are translated), and anything that speaks the OpenAI API, such as OpenAI, Groq, OpenRouter or LM Studio.
- **Fallback**: each model has an ordered list of providers. Timeouts, 429s and 5xx move on to the next one.
- **Response cache** in Redis, isolated per client.
- **Rate limits** per client: a token bucket in Redis (atomic Lua script) shared by every replica, or in memory without Redis.
- **Usage and cost tracking** in Postgres, written in the background and served by `GET /v1/usage`.
- **Observability**: Prometheus metrics, a ready-made Grafana dashboard, and JSON logs with request IDs.

Redis and Postgres are optional. Without them the gateway still routes, authenticates and rate-limits.

## Quick start

You need Docker. The default config uses a mock provider, so no API key is required.

```bash
git clone https://github.com/HIMMIREDA/llmgw.git
cd llmgw
make up
```

```bash
curl -i http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer sk-llmgw-dev-123" \
  -H "Content-Type: application/json" \
  -d '{"model": "mock-model", "messages": [{"role": "user", "content": "Hello!"}]}'
```

Send it twice: the second response has `X-LLMGW-Cache: HIT`. Then see what it cost:

```bash
curl http://localhost:8080/v1/usage -H "Authorization: Bearer sk-llmgw-dev-123"
```

| Service | URL |
|---|---|
| Gateway | http://localhost:8080 |
| Grafana dashboard | http://localhost:3000 |
| Prometheus | http://localhost:9090 |

`make down` stops everything. The key `sk-llmgw-dev-123` is public, so replace it before you expose the gateway.

### Use it from an OpenAI SDK

Only the base URL and the key change:

```python
from openai import OpenAI

client = OpenAI(base_url="http://localhost:8080/v1", api_key="sk-llmgw-dev-123")

response = client.chat.completions.create(
    model="mock-model",
    messages=[{"role": "user", "content": "Hello!"}],
)
print(response.choices[0].message.content)
```

Streaming works the same way:

```python
stream = client.chat.completions.create(
    model="mock-model",
    messages=[{"role": "user", "content": "Hello!"}],
    stream=True,
)
for chunk in stream:
    if chunk.choices:
        print(chunk.choices[0].delta.content or "", end="", flush=True)
```

### Tools and images

Both work with every provider. For Anthropic, llmgw translates the tools, the tool calls and the images. The two scripts need [uv](https://docs.astral.sh/uv/) and a real model from your `config.yaml`, because the mock provider can't call tools or see images:

```bash
uv run examples/tools.py YOUR_MODEL
uv run examples/image.py YOUR_MODEL docs/images/grafana.png "What does this dashboard show?"
```

- [`examples/tools.py`](examples/tools.py): the model calls a Python function, gets the results and answers.
- [`examples/image.py`](examples/image.py): sends a local image as base64. Use a model that accepts images.

## Architecture

```mermaid
flowchart LR
    apps["Your apps<br/>(OpenAI SDK, curl)"] -->|"/v1/chat/completions"| auth

    subgraph gw["llmgw"]
        direction LR
        auth["Auth"] --> rl["Rate limit"] --> cache["Cache"] --> router["Router<br/>+ fallback"]
        router --> rec["Usage recorder<br/>(async)"]
    end

    router --> providers["Providers<br/>OpenAI, Anthropic, Groq,<br/>OpenRouter, LM Studio"]
    rl <--> redis[("Redis")]
    cache <--> redis
    rec --> pg[("Postgres")]
    grafana["Grafana"] --> prom["Prometheus"] -->|"scrapes /metrics"| gw
```

### Life of a request

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant G as llmgw
    participant R as Redis
    participant A as Provider A
    participant B as Provider B
    participant P as Postgres

    C->>G: POST /v1/chat/completions
    G->>G: Check API key (sha256)
    G->>R: Take a token (Lua script)
    break bucket empty
        G-->>C: 429 + Retry-After
    end
    G->>R: Look up the response
    alt cache hit
        R-->>G: Cached response
        G-->>C: 200, X-LLMGW-Cache: HIT
    else cache miss
        G->>A: Chat request
        A-->>G: 503
        G->>B: Same request (fallback)
        B-->>G: 200
        G->>R: Store the response
        G-->>C: 200, X-LLMGW-Provider: B
    end
    G--)P: Usage event (background)
```

**When does it fall back?** On network errors, timeouts, and 401, 402, 403, 408, 429 or 5xx from the provider. Any other 4xx means the request itself is wrong, so it goes straight back to the client.

### Streaming

With `"stream": true`, chunks go out as they arrive and the cache is skipped. Every provider's stream becomes the same OpenAI chunks, Anthropic's included.

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant G as llmgw
    participant A as Provider A
    participant B as Provider B
    participant P as Postgres

    C->>G: POST /v1/chat/completions, stream: true
    G->>A: Open a stream
    A--xG: Fails before the first chunk
    Note over G: Nothing sent yet, so it can fall back
    G->>B: Open a stream
    B-->>G: First chunk
    G-->>C: 200 text/event-stream, first chunk
    loop until the answer is complete
        B-->>G: Chunk
        G-->>C: Chunk, sent right away
    end
    B-->>G: Token counts
    G-->>C: data: [DONE]
    G--)P: Usage event (background)
```

- **The provider breaks after the first chunk:** the client already has part of the answer, so there is no fallback. It gets an `error` event and no `[DONE]`.
- **The client leaves:** the provider call is cancelled, and the tokens received so far are recorded as an estimate.

## Configuration

llmgw reads `config.yaml`, or the file named in `CONFIG_PATH`. Unknown fields and invalid values stop it at startup with a clear message.

```yaml
server:
  host: 0.0.0.0
  port: 8080
  readHeaderTimeout: 5 # seconds

providers:
  groq:
    type: openai # speaks the OpenAI API
    baseURL: https://api.groq.com/openai/v1
    apiKeyEnv: GROQ_API_KEY # name of the env var, never the key itself
    timeout: 120s
    prices: # USD per 1M tokens
      qwen/qwen3.8-27b: { input: 0.59, output: 0.79 }
  openrouter:
    type: openai
    baseURL: https://openrouter.ai/api/v1
    apiKeyEnv: OPENROUTER_API_KEY
    timeout: 120s
    prices:
      qwen/qwen3.8-27b: { input: 0.5, output: 0.7 }

routes: # model -> providers, in fallback order
  qwen/qwen3.8-27b: [groq, openrouter]

clientKeys:
  - name: my-app
    keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40
    rateLimit: # optional
      requestsPerMinute: 60
      burst: 10

cache: # optional
  redisURL: redis://localhost:6379/0
  ttl: 1h

usage: # optional
  postgresURL: postgres://llmgw:llmgw@localhost:5432/llmgw?sslmode=disable
```

- **`providers.<name>.type`** is `openai`, `anthropic` or `mock`. It defaults to the provider's name.
- **`timeout`** covers the whole answer. For a stream, it limits the wait for the first byte, then each silence, so a long answer is never cut.
- **`prices`** are required for every model a provider is routed to. Check your provider's current prices (the ones above are examples), and use `0` for free or local models.
- **`keyHash`** is the sha256 of a client key. Create a key and its hash with:

```bash
key="sk-$(openssl rand -hex 24)"
echo "key:     $key"
echo "keyHash: $(printf %s "$key" | sha256sum | cut -d' ' -f1)"
```

## API

| Endpoint | Auth | Description |
|---|---|---|
| `POST /v1/chat/completions` | yes | OpenAI chat completions |
| `GET /v1/usage?from=&to=` | yes | The caller's requests, tokens and cost by model and provider. RFC 3339 dates, last 30 days by default |
| `GET /healthz` | no | Liveness check |
| `GET /metrics` | no | Prometheus metrics. Keep it on a private network |

Send `Cache-Control: no-cache` to skip the cache for one request.

| Response header | Meaning |
|---|---|
| `X-LLMGW-Provider` | Provider that answered |
| `X-LLMGW-Attempts` | Number of providers tried |
| `X-LLMGW-Cache` | `HIT` or `MISS` |
| `X-Request-ID` | ID to search for in the logs |
| `Retry-After` | Seconds to wait after a 429 |

## Observability

`make up` provisions this dashboard. It covers traffic, latency, time to first token, providers, cache, tokens and spend.

![Grafana dashboard for llmgw](docs/images/grafana.png)

<sub>Load generated against simulated providers, one of them failing 6% of its calls. Half of the requests are streams.</sub>

<details>
<summary><b>All metrics</b></summary>

| Metric | Labels |
|---|---|
| `llmgw_http_requests_total` | `route`, `method`, `status` |
| `llmgw_http_request_duration_seconds` | `route`, `method` |
| `llmgw_http_requests_in_flight` | |
| `llmgw_provider_requests_total` | `provider`, `model`, `outcome` |
| `llmgw_provider_request_duration_seconds` | `provider`, `model` |
| `llmgw_provider_time_to_first_token_seconds` (streaming only) | `provider`, `model` |
| `llmgw_fallbacks_total` | `model` |
| `llmgw_cache_requests_total` | `result` |
| `llmgw_rate_limited_total` | `client` |
| `llmgw_tokens_total` | `provider`, `model`, `kind` |
| `llmgw_cost_usd_total` | `provider`, `model` |
| `llmgw_usage_events_dropped_total` | |

The `_seconds` metrics are native histograms. Your Prometheus needs `scrape_native_histograms: true` (3.8 or later).

</details>

## Performance

At 1,000 requests per second, the gateway answers 95% of requests in about half a millisecond. The mock provider replies instantly, so this is the time llmgw adds, not the speed of a model.

| Scenario | p50 | p95 | p99 |
|---|---|---|---|
| Normal request | 0.37 ms | 0.51 ms | 0.72 ms |
| Streaming, whole stream | 0.40 ms | 0.60 ms | 0.90 ms |
| Cache hit | 0.49 ms | 0.69 ms | 1.04 ms |

- **Highest rate:** 6,000 requests per second passed all 3 runs, with a p95 under 2 ms. At 8,000, one run in 3 failed because k6 couldn't send on time. The gateway was only using about one core.
- **A cache hit looks slower** only because the mock is instant: a hit costs a round trip to Redis, but saves the call to a real model, which takes hundreds of milliseconds or more.

<sub>k6, llmgw and Redis on the same 4 vCPU cloud VM (Intel Xeon, 2.1 GHz). 12 seconds per run, middle of 3 runs by p95. No rate limit or usage tracking.</sub>

Run it yourself. You need Docker and Go:

```bash
CONFIG_PATH=bench/gateway.yaml go run ./cmd/llmgw > /tmp/llmgw.log 2>&1
```

```bash
# in a second terminal
make load_test                # 1,000 requests per second for 30s
make load_test STREAM=1       # streaming
make load_test RATE=4000      # find your limit
```

For cache hits, start a Redis on port 6379 (`docker run --rm -p 6379:6379 redis:7-alpine`) and use `bench/gateway-cache.yaml`. The test fails by itself if 1% of requests fail, if p95 reaches 10 ms, or if k6 can't keep up with the rate.

## Design decisions

- **Redis failures never block traffic.** Each cache or rate-limit call has a 100 ms budget. If Redis is slow or down, the request goes through and a warning is logged. The cost is that limits aren't enforced during an outage.
- **Rate limiting is one Lua script.** Refilling the bucket and taking a token happen atomically, so two replicas can't spend the same token. The time comes from the gateway, which keeps tests deterministic. The script never moves a bucket's clock backwards, so a replica running behind can't create tokens.
- **Usage tracking never slows a response.** Events go into a bounded queue and background workers write them to Postgres. If the queue fills up, events are dropped and counted in `llmgw_usage_events_dropped_total`.
- **Streams are billed too.** The gateway always asks the provider for the token counts, and only shows them to clients that set `include_usage`. If a stream stops before the counts arrive, for example because the client left, the gateway records an estimate (about 4 characters per token) and logs a warning.
- **Clients never share cached responses.** The client name is part of the cache key.
- **Metrics are decorators.** Providers, cache, limiter and recorder are wrapped behind their interfaces. Only the fallback counter lives in the request handler.
- **Metric labels are bounded.** Unknown paths are grouped under `route="other"`, so a scanner can't create endless time series.

## Development

You need Go 1.27 or later.

```bash
cp config.example.yaml config.yaml
make run    # start the gateway
make test   # all tests, with the race detector
make lint   # golangci-lint
make bench  # Go benchmarks
```

Redis tests run against an in-process server. To include the Postgres tests, set `LLMGW_TEST_POSTGRES_URL`.

```
cmd/llmgw            entry point and wiring
internal/api         OpenAI request and response types
internal/server      routes and handlers
internal/middleware  auth, rate limit, logging, request IDs, HTTP metrics
internal/provider    provider interface, OpenAI, Anthropic, mock
internal/cache       Redis response cache
internal/ratelimit   token bucket, in memory and in Redis
internal/usage       prices, cost, Postgres store, async recorder
internal/metric      Prometheus metrics
bench                k6 load test and its gateway configs
examples             Python scripts for tools and images
deploy               Docker Compose, Prometheus, Grafana
```

## Roadmap

**v0.2.0**
- [x] Streaming responses (SSE)
- [x] Load tests with k6 and Go benchmarks
- [x] Function calling and image input examples

**Ideas for later**: circuit breaker, API to manage client keys, OpenTelemetry tracing, embeddings, Gemini provider, Kafka pipeline for usage events.

## License

[MIT](LICENSE)
