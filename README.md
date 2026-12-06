# GenAI OpenAI Bridge

Windows desktop proxy connecting Gemini Native clients to OpenAI-compatible models.

**[Download the latest Windows release](https://github.com/kevin110407li-eng/genai-openai-bridge/releases/latest)** · [Quick start](docs/QUICKSTART.md) · [Release notes](docs/RELEASE-v1.1.1.md)

The desktop app includes an offline **Setup Guide** for configuration, client connections, model testing, troubleshooting, and optional CC Switch effort aliases. Existing configuration locations and proxy behavior are unchanged. Desktop, sidebar, and tray branding use a neutral two-way routing icon; regenerate desktop assets with `go run ./scripts/icon`.

Request preparation keeps the translated request in memory until its final JSON encoding, avoiding an extra encode/decode cycle for streaming. Log updates are combined per animation frame and only rebuild the visible log table. To measure request preparation locally, run `go test ./internal/proxy -run '^$' -bench BenchmarkPrepareStreamingRequest -benchmem`. These measurements exclude network latency and model generation time.

A lightweight Windows desktop application (Go + Wails v2) that translates Google Gemini Native (`genai`) API requests into OpenAI-compatible (`/v1/chat/completions`) requests, with zero-buffer SSE streaming, a system tray, live request logs, hot-reloadable configuration, and a built-in model tester.

## Features

- **Gemini Native (`genai`) → OpenAI Translation:** Exposes `/v1beta/models`, `:generateContent`, `:streamGenerateContent?alt=sse`, and `/health`, translating system instructions, multimodal `inlineData`, tool calls, schema types, and reasoning/thinking output.
- **Low-Latency Streaming:** Persistent HTTP/2 + Keep-Alive connection pool with pass-through SSE flushing (`http.Flusher`).
- **Provider-Agnostic:** Works with any OpenAI-compatible upstream (OpenAI, OpenRouter, DeepSeek, Groq, Ollama, LiteLLM, etc.)—no hardcoded provider defaults.
- **Hot-Reloadable Settings:** Edit upstream URL, API keys, and listen port in the GUI and apply changes without restarting the app.
- **Connections & Model Tester:** Client connection details, upstream `/models` discovery, and live TTFT latency testing; optional CC Switch integration.
- **Live Request Log:** In-memory 200-entry ring buffer showing endpoint, model, status, TTFT, duration, and token counts.
- **Opt-in Antigravity Effort Aliases:** Five grouped choices for explicitly configured models, preserving the original upstream model ID and sending `low`, `medium`, `high`, `xhigh`, or `max` without downgrading.
- **Windows System Tray & Auto-Start:** Minimize to tray on close and optional "Start with Windows" (`HKCU\...\Run`).

## Prerequisites

- **Go** matching the version declared in `go.mod`
- **Node.js & npm**
- **Microsoft Edge WebView2 Runtime** (pre-installed on Windows 10/11)
- **Wails v2 CLI:** `go install github.com/wailsapp/wails/v2/cmd/wails@latest`

## Development & Build

```powershell
# Install frontend dependencies
cd frontend
npm install
cd ..

# Run in development mode
wails dev

# Run tests
go test ./...

# Build standalone Windows executable (output: build/bin/genai-openai-bridge.exe)
wails build

# Package a release ZIP, guides, and SHA-256 checksums under dist/release/
./scripts/package-windows.ps1 -Version 1.1.0
```

## Configuration

Settings are persisted in `%APPDATA%\genai-openai-proxy\config.json` and can also be seeded from `.env` or environment variables (see `.env.example`):

- `PORT`: Local listen port (default `8318`)
- `UPSTREAM_BASE_URL`: OpenAI-compatible upstream base URL (e.g. `https://api.openai.com/v1`)
- `OPENAI_API_KEY`: Upstream API key
- `PROXY_API_KEY`: Optional local key required by clients (leave empty or use `local-proxy`)

## Antigravity: five effort choices through CC Switch

CC Switch's Gemini Native (`genai`) routing only publishes three entries from
`effortVariants`, even if five were selected. This app can instead publish five
ordinary model aliases. Antigravity groups their display names into one model's
effort menu. Every alias is stripped **inside this proxy**, so the upstream sees
the same original model ID; only `reasoning_effort` changes.

1. In **Settings**, enter the original upstream model IDs under **Reasoning
   Effort Aliases**, one per line. Enable **Reasoning Effort Aliases** and
   save. This is opt-in: confirm that your provider accepts the requested levels.
2. Open **Connections & Tester** and select **Copy Gateway JSON**. Alternatively,
   use CC Switch's model picker and display-name fields without editing JSON;
   the app's **Setup Guide** contains the steps.
3. In CC Switch, edit the **provider pointing at this proxy**, retaining its
   existing base URL and key. Merge the copied object into its `gateway` object.
   The export contains only opted-in models when aliases are enabled. Preserve
   other model entries you still need. Copy each original model's context/output
   limits to its five alias entries, if configured. Do **not** add `effortVariants`
   to alias entries, or CC Switch will rewrite their requests again.
4. Save using CC Switch's **Routing or Aggregation** mode and refresh/reopen
   Antigravity's model list if needed. Direct mode cannot strip CC Switch aliases.
5. In this app's tester, select the original model and an effort, then test. The
   result and request logs identify the actual upstream model and effort. These
   are live requests and may incur your provider's normal charges.

| App choice | Native Antigravity label | Upstream value |
| --- | --- | --- |
| Low | Low | `low` |
| Medium | Medium | `medium` |
| High | High | `high` |
| Extra | Extra (registered as XHigh) | `xhigh` |
| Ultra | Max | `max` |

Antigravity 2.38's native parser recognizes `(XHigh)` and `(Max)`, not `(Ultra)`.
This integration intentionally does not patch the host UI, Prism, its settings,
its storage, or its running controls. The fifth native label therefore remains
**Max**. Host grouping/persistence is owned by Antigravity and may change between
versions; the proxy itself does not store conversation selections.

Aliases use the reserved suffix `-ccs-effort-<value>` and are enabled only for
the configured model allowlist. Disabled, unregistered, or malformed aliases
return HTTP 400 rather than being sent upstream. Existing conversations using
the original model ID continue to work. Upstream rejection of a level is returned
unchanged for both streaming and non-streaming requests; no retry at a lower
effort is performed. Disabling aliases also requires removing their entries from
CC Switch (or selecting an original model); stale selections will fail explicitly.

The persisted settings are `effortAliasesEnabled` (default `false`) and
`effortAliasModels` (default empty). The export does not edit CC Switch's database
or carry upstream credentials.

## License

[MIT](LICENSE)
