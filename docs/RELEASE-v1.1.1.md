# GenAI OpenAI Bridge v1.1.1

This release updates the product, executable, and GitHub repository name to **GenAI OpenAI Bridge**. It retains the v1.1.0 proxy features and configuration compatibility. Earlier preview artifacts used the temporary name API Bridge.

## Downloads

- `genai-openai-bridge-v1.1.1-windows-amd64.zip`: app, quick-start guide, README, license, and checksum.
- `genai-openai-bridge.exe`: standalone Windows x64 executable.
- `SHA256SUMS.txt`: checksums for both downloads.

Requires Microsoft Edge WebView2 Runtime. The executable is not code-signed.

## Upgrade

Quit an older copy from its tray menu, extract the ZIP to a permanent folder, and run `genai-openai-bridge.exe`. Existing settings remain at `%APPDATA%\genai-openai-proxy\config.json`; they are not moved or reset. If Windows startup is enabled, disable and re-enable it from the renamed app so its shortcut uses the new executable path.

The product rename does not alter routing, effort-alias settings, or client configuration. See the included `QUICKSTART.md` and built-in Setup Guide.
