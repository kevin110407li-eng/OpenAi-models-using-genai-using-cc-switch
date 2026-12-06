# GenAI → OpenAI Proxy Desktop

A lightweight Windows desktop application (Go + Wails v2) that translates Google Gemini Native (`genai`) API requests into OpenAI-compatible (`/v1/chat/completions`) requests, with zero-buffer SSE streaming, a system tray, live request logs, hot-reloadable configuration, and a built-in model tester.

## Features

- **Gemini Native (`genai`) → OpenAI Translation:** Exposes `/v1beta/models`, `:generateContent`, `:streamGenerateContent?alt=sse`, and `/health`, translating system instructions, multimodal `inlineData`, tool calls, schema types, and reasoning/thinking output.
- **Low-Latency Streaming:** Persistent HTTP/2 + Keep-Alive connection pool with pass-through SSE flushing (`http.Flusher`).
- **Provider-Agnostic:** Works with any OpenAI-compatible upstream (OpenAI, OpenRouter, DeepSeek, Groq, Ollama, LiteLLM, etc.)—no hardcoded provider defaults.
- **Hot-Reloadable Settings:** Edit upstream URL, API keys, and listen port in the GUI and apply changes without restarting the app.
- **CC Switch & Model Tester:** One-click copy for CC Switch (`Gemini Native / genai`) fields, upstream `/models` discovery, and live TTFT latency testing.
- **Live Request Log:** In-memory 200-entry ring buffer showing endpoint, model, status, TTFT, duration, and token counts.
- **Windows System Tray & Auto-Start:** Minimize to tray on close and optional "Start with Windows" (`HKCU\...\Run`).

## Prerequisites

- **Go** 1.21+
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

# Build standalone Windows executable (output: build/bin/genai-openai-proxy-desktop.exe)
wails build
```

## Configuration

Settings are persisted in `%APPDATA%\genai-openai-proxy\config.json` and can also be seeded from `.env` or environment variables (see `.env.example`):

- `PORT`: Local listen port (default `8318`)
- `UPSTREAM_BASE_URL`: OpenAI-compatible upstream base URL (e.g. `https://api.openai.com/v1`)
- `OPENAI_API_KEY`: Upstream API key
- `PROXY_API_KEY`: Optional local key required by clients (leave empty or use `local-proxy`)

## License

[MIT](LICENSE)
