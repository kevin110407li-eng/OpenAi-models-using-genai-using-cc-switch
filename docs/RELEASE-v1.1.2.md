# GenAI OpenAI Bridge v1.1.2

- **Antigravity Image Input** in **Connections & Tester** checks the regular Antigravity profile and offers a one-click configuration repair for GPT effort aliases. It uses the live CC Switch GenAI catalog and backs up the profile before applying changes.
- **Automatically Restore Antigravity Image Input** is an opt-in setting. While the bridge runs, it checks every 30 seconds, including in the system tray, and skips Google account mode. Restart Antigravity after a repair to load the updated configuration.
- The built-in **Setup Guide** covers the CC Switch provider and Aggregation prerequisites. First-time CC Switch setup takes place in CC Switch.
- The bridge forwards images returned by tools and shows inline, tool-returned, and forwarded image counts in Live Logs.
- Updated Windows app, sidebar, and tray icons.

## Windows downloads

- `genai-openai-bridge-v1.1.2-windows-amd64.zip` includes the app, quick-start guide, license, and checksum.
- `genai-openai-bridge.exe` is the standalone Windows x64 executable.
- `SHA256SUMS.txt` contains the checksums for both downloads.

The app requires Microsoft Edge WebView2 Runtime. To upgrade, quit the existing bridge from the system tray and replace its executable so the existing startup shortcut continues to work. The app uses the existing settings in `%APPDATA%\genai-openai-proxy\config.json`.
