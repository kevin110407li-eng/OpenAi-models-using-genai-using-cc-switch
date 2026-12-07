# GenAI OpenAI Bridge: Windows Quick Start

## Launch

1. Extract the ZIP to a permanent folder. The executable is named `genai-openai-bridge.exe`.
2. Quit any older copy using its system-tray **Quit** menu. Closing its window may only minimize it.
3. Run `genai-openai-bridge.exe`. The app requires the Microsoft Edge WebView2 Runtime, normally included with Windows 10/11.
4. Open **Setup Guide** in the sidebar for the full offline instructions.

This release is a standalone executable, not an installer. It is not code-signed; Windows may display a publisher warning. Verify the download using the release's SHA-256 checksums.

## Configure

- In **Settings**, enter your OpenAI-compatible upstream base URL, such as `https://api.example.com/v1`, and your provider API key.
- Under **Upstream API**, choose **OpenAI Compatible (Chat Completions)** or **OpenAI Responses** based on the endpoint your provider supports.
- Keep port `8318` unless it is already used. Optionally set a separate local Proxy API Key.
- Save settings and start the proxy from Dashboard if needed.
- Configure your Gemini Native / genai client to use `http://127.0.0.1:8318` and the local proxy key, if set.
- Use **Connections & Tester** to verify a model. Tests contact your upstream provider and can incur charges.

Existing settings remain in `%APPDATA%\genai-openai-proxy\config.json`; the branding change does not move them. The ZIP contains no API keys or user configuration. Keys saved by the app are not encrypted.

If you use **Start with Windows**, disable and re-enable it after moving to this executable so the startup entry points to the new permanent location.

## Optional effort aliases

Aliases are disabled by default. Enable them only for model IDs whose provider supports `low`, `medium`, `high`, `xhigh`, and `max`. Every alias uses the same original upstream model ID.

For CC Switch, use the Gemini Native protocol and Routing or Aggregation mode. Refresh its model picker and select the five aliases for each opted-in model. In each row's display-name field, use the same stem followed by `(Low)`, `(Medium)`, `(High)`, `(XHigh)`, or `(Max)`. Leave CC Switch's thinking-level / effort-variants control unset. The built-in guide explains this setup without editing JSON.

Antigravity displays the highest tier as **Max**, not Ultra. Unsupported effort requests return errors rather than silently downgrading. This app does not patch client extensions or their settings.

## Verify a download

In PowerShell:

```powershell
Get-FileHash .\genai-openai-bridge-v1.1.3-windows-amd64.zip -Algorithm SHA256
```

Compare the result with the matching entry in `SHA256SUMS.txt` from the GitHub release. These checksums detect mismatched or corrupted downloads; they are not a publisher signature.
