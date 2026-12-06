# GenAI OpenAI Bridge v1.1.0

A Windows desktop proxy that connects Gemini Native clients to OpenAI-compatible Chat Completions providers. This was the first release after the product was renamed to **GenAI OpenAI Bridge**.

## Changes

- New neutral desktop, sidebar, and system-tray icons.
- Offline Setup Guide covering client connections, credentials, troubleshooting, and optional CC Switch configuration through its visual form.
- Opt-in reasoning-effort aliases with five choices and the original upstream model ID preserved.
- Model tester and request logs show the effective upstream model and reasoning effort.
- Faster request preparation by removing redundant JSON conversion; log rendering updates only the visible table and combines bursts of updates.
- Normalize numeric-string schema constraints for compatible tool definitions.

## Downloads

- **genai-openai-bridge-v1.1.0-windows-amd64.zip**: recommended; includes the executable, quick-start guide, README, license, and an executable checksum.
- **genai-openai-bridge.exe**: standalone Windows x64 executable.
- **SHA256SUMS.txt**: checksums for the ZIP and executable.

Requires Microsoft Edge WebView2 Runtime. This executable is not code-signed.

## Upgrade

Quit the previous app from its tray menu, extract the ZIP to a permanent folder, and launch `genai-openai-bridge.exe`. Existing settings stay in `%APPDATA%\genai-openai-proxy\config.json`. If Start with Windows is enabled, disable and re-enable it in the new app to update the executable path.

Effort aliases remain optional. Antigravity calls the highest grouped tier Max; the upstream must support the requested effort. No changes to Prism or other client extensions are required.

## Validation

Go tests and race checks, frontend TypeScript/production build, and Windows Wails build passed locally. UI checks covered guide navigation and log updates. A local request-preparation benchmark reduced time from about 1.24 ms to 0.61 ms for a roughly 200 KB conversation; this does not measure network or model-generation latency.
