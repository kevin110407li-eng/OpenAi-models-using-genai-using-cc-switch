export interface Config {
  port: string;
  upstreamBaseUrl: string;
  upstreamApi: "chat_completions" | "responses";
  openaiApiKey: string;
  proxyApiKey: string;
  autoStart: boolean;
  minimizeToTray: boolean;
  effortAliasesEnabled: boolean;
  effortAliasModels: string[];
  autoRepairAntigravityImages: boolean;
}

export interface Stats {
  running: boolean;
  listenAddr: string;
  uptimeSec: number;
  totalRequests: number;
  activeRequests: number;
  avgTtftMs: number;
}

export interface RequestLog {
  images?: { inline: number; tool: number; forwarded: number };
  id: number;
  timestamp: string;
  endpoint: string;
  model: string;
  statusCode: number;
  ttftMs: number;
  durationMs: number;
  promptTokens: number;
  completionTokens: number;
  error?: string;
  upstreamModel?: string;
  reasoningEffort?: string;
}

export interface TestResult {
  ok: boolean;
  model: string;
  reply: string;
  ttftMs: number;
  durationMs: number;
  error?: string;
  upstreamModel?: string;
  reasoningEffort?: string;
}

export interface EffortAlias {
  id: string;
  model: string;
  effort: string;
  label: string;
  displayName: string;
}

export interface CCSwitchInfo {
  protocol: string;
  baseUrl: string;
  apiKey: string;
  models: string[];
  effortAliases: EffortAlias[];
  gatewayJson: string;
}

export type ViewId = "dashboard" | "settings" | "ccswitch" | "logs" | "guide";
export interface AntigravityImageStatus {
  modelCount: number;
  aliasCount: number;
  ready: boolean;
  applied: boolean;
  backupPath?: string;
}
