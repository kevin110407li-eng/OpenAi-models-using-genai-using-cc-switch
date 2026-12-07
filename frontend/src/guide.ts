// Static, offline documentation. No credentials or external services are needed.
export const setupGuide = `
  <section class="view" id="view-guide">
    <div class="page-header"><div>
      <h1 class="page-title">Setup Guide</h1>
      <p class="page-subtitle">Connect a client, verify requests, and explore optional integrations.</p>
    </div></div>
    <div class="card guide-content">
      <h2>What this app does</h2>
      <p>The bridge translates Gemini Native requests to Chat Completions or OpenAI Responses and translates the provider's replies back to Gemini Native.</p>
      <p>It is not an OpenAI-compatible server for incoming requests, and it does not add capabilities your upstream model lacks. You can use any compatible client; CC Switch is optional.</p>
      <h2>1. Configure the upstream</h2>
      <ol>
        <li>Open <strong>Settings</strong> and enter your provider's base URL with its API prefix, such as <code>https://api.example.com/v1</code>. Under <strong>Upstream API</strong>, choose <strong>OpenAI Compatible (Chat Completions)</strong> for <code>/chat/completions</code> or <strong>OpenAI Responses</strong> for <code>/responses</code>. The bridge appends the endpoint to the base URL.</li>
        <li>Enter the upstream API key if the provider requires one. It is sent only to the upstream provider.</li>
        <li>Choose a free local port (default <code>8318</code>). Optionally set a separate <strong>Proxy API Key</strong> to authenticate clients.</li>
        <li>Choose <strong>Save &amp; Hot-Reload</strong>, then start the proxy from <strong>Dashboard</strong> if it is stopped.</li>
      </ol>
      <h2>2. Connect a client</h2>
      <p>Select <strong>Gemini Native / genai</strong> in a compatible client and use the local address shown in the app, normally <code>http://127.0.0.1:8318</code>. Model IDs must match those accepted by your upstream provider.</p>
      <p>The proxy serves <code>GET /v1beta/models</code>, <code>POST /v1beta/models/{model}:generateContent</code>, and <code>POST /v1beta/models/{model}:streamGenerateContent</code>. If the client expects a complete API prefix, append <code>/v1beta</code> once, not twice.</p>
      <p>If you set a Proxy API Key, supply that key to the client, not your upstream key. The proxy accepts <code>x-goog-api-key</code>, <code>?key=</code>, or a Bearer token. With no proxy key configured, local requests need no authentication.</p>
      <h2>3. Verify the connection</h2>
      <p>Open <strong>Connections &amp; Tester</strong>, fetch models, select one (or enter an ID), and click <strong>Test Model</strong>. Tests contact your provider and may incur charges. An upstream without model discovery can still accept a manually entered ID.</p>
      <p>Use <strong>Live Logs</strong> to inspect status, timing, token usage, and the effective upstream model and reasoning effort. The tester displays its own result; it sends directly upstream rather than through the local client endpoint.</p>
      <h2>Optional: CC Switch and Antigravity</h2>
      <p>In CC Switch, add or edit an Antigravity provider with this proxy's local address and the <strong>Gemini Native (genai)</strong> protocol. Use the proxy key, if configured. Keep the upstream credentials in this app. For mixed-provider aggregation, keep participating providers on the same protocol.</p>
      <details>
        <summary>Five reasoning-effort choices</summary>
        <ol>
          <li>In Settings, list the original upstream model IDs under <strong>Reasoning Effort Aliases</strong>, one per line, and enable aliases. Only opt in models whose provider accepts the requested levels.</li>
          <li>In CC Switch's model picker, refresh and select all five <code>-ccs-effort-</code> aliases for each chosen model. Deselect that model's original entry to avoid duplicate rows. Keep unrelated models.</li>
          <li>Apply the selection. Expand each model row using its left arrow. Give all five entries the same display-name stem with the suffixes shown below. Leave the model IDs unchanged and the thinking-level / effort-variants control <strong>unset</strong>.</li>
          <li>Copy the original model's context and output limits to its aliases if needed. Save in <strong>Routing or Aggregation</strong> mode, then reload the client's model list.</li>
        </ol>
        <div class="table-wrap"><table><thead><tr><th>Alias suffix</th><th>Example display name</th><th>Upstream effort</th></tr></thead><tbody>
          <tr><td>low</td><td>My Model (Low)</td><td>low</td></tr>
          <tr><td>medium</td><td>My Model (Medium)</td><td>medium</td></tr>
          <tr><td>high</td><td>My Model (High)</td><td>high</td></tr>
          <tr><td>xhigh</td><td>My Model (XHigh)</td><td>xhigh</td></tr>
          <tr><td>max</td><td>My Model (Max)</td><td>max</td></tr>
        </tbody></table></div>
        <p>Use a different stem for each underlying model. Antigravity recognizes the English suffixes in parentheses: XHigh appears as Extra, and the highest tier appears as Max, not Ultra. A suffix such as (Ultra) creates a separate row rather than a grouped tier.</p>
        <p>The same original model is sent upstream for every alias. Unsupported levels return an error; the app never silently retries at a lower effort. Disabling aliases requires removing stale alias selections in the client. This feature does not change client extensions or their settings.</p>
        <p>The Connections page also offers a gateway JSON export for clients that allow configuration editing. Using the CC Switch form above does not require editing JSON.</p>
      </details>
      <h2>One-click Antigravity image input</h2>
      <p><strong>Configure Image Input</strong> uses your existing CC Switch connection to enable direct PNG attachments for GPT effort aliases in your regular Antigravity profile.</p>
      <ol>
        <li>In the bridge's <strong>Settings</strong>, save your upstream URL and API key, enable <strong>Reasoning Effort Aliases</strong> for your GPT models, and make sure the bridge is running.</li>
        <li>In <strong>CC Switch → Antigravity</strong>, add the bridge as a <strong>Gemini Native (genai)</strong> provider, select its aliases as described above, and include the provider in <strong>Aggregation</strong> mode. If Antigravity is using Google account mode, switch it to the CC Switch gateway first. You can return to Google account mode later.</li>
        <li>In the bridge, open <strong>Connections → Antigravity Image Input</strong>. The status check runs when you open the page. If it reports that an update is needed, click <strong>Configure Image Input</strong>, then restart Antigravity using your usual shortcut.</li>
      </ol>
      <p>The button backs up the regular Antigravity configuration and writes the current mixed-provider model list with image input enabled for the GPT aliases. If the button is disabled and the status says image input is configured, setup is complete.</p>
      <p>To recover automatically after CC Switch rewrites the list, enable <strong>Automatically Restore Antigravity Image Input</strong> in bridge Settings and save. The bridge checks every 30 seconds while running, including in the tray, and backs up the profile before each repair. Google account mode is skipped. Restart Antigravity if a repair happens while it is open.</p>
      <h2>Troubleshooting &amp; safety</h2>
      <ul>
        <li><strong>Port already in use:</strong> quit the other proxy from its tray menu or choose another port and update the client's address.</li>
        <li><strong>401 / 403:</strong> check the local proxy key and upstream provider key separately.</li>
        <li><strong>404 / model not found:</strong> check the API base URL and exact model ID. Do not send the proxy's alias IDs directly to the upstream provider.</li>
        <li><strong>Unsupported effort:</strong> try a level your provider accepts. A successful ordinary request does not prove support for every effort.</li>
        <li><strong>Window disappears:</strong> closing can minimize to the system tray. Use the tray menu's Quit to stop the app completely. Start with Windows and minimize-to-tray behavior are configurable in Settings.</li>
        <li><strong>Credentials:</strong> settings, including keys, are stored locally in the app's config file; they are not encrypted by this app. Keep keys out of screenshots, source control, and shared exports. Rotate a key if exposed.</li>
      </ul>
      <p>The listener binds to localhost. Your prompts and files still go to your chosen upstream provider. This guide is available offline.</p>
    </div>
  </section>
`;
