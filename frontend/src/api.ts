import type { AntigravityImageStatus, CCSwitchInfo, Config, RequestLog, Stats, TestResult } from "./types";

interface WailsAppBindings {
  GetStatus(): Promise<Stats>;
  StartProxy(): Promise<Stats>;
  StopProxy(): Promise<Stats>;
  RestartProxy(): Promise<Stats>;
  GetConfig(): Promise<Config>;
  SaveConfig(cfg: Config): Promise<Stats>;
  FetchModels(): Promise<string[]>;
  TestModel(model: string): Promise<TestResult>;
  GetLogs(): Promise<RequestLog[]>;
  ClearLogs(): Promise<void>;
  GetCCSwitchInfo(): Promise<CCSwitchInfo>;
  CheckAntigravityImages(): Promise<AntigravityImageStatus>;
  ConfigureAntigravityImages(): Promise<AntigravityImageStatus>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (...data: unknown[]) => void): () => void;
  EventsOff(eventName: string, ...additionalEventNames: string[]): void;
  ClipboardSetText?(text: string): Promise<boolean>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBindings;
      };
    };
    runtime?: WailsRuntime;
  }
}

function getApp(): WailsAppBindings {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error("Wails backend bindings are unavailable (run inside desktop app).");
  }
  return app;
}

export function isWailsEnv(): boolean {
  return Boolean(window.go?.main?.App);
}

export const api = {
  getStatus: (): Promise<Stats> => getApp().GetStatus(),
  startProxy: (): Promise<Stats> => getApp().StartProxy(),
  stopProxy: (): Promise<Stats> => getApp().StopProxy(),
  restartProxy: (): Promise<Stats> => getApp().RestartProxy(),
  getConfig: (): Promise<Config> => getApp().GetConfig(),
  saveConfig: (cfg: Config): Promise<Stats> => getApp().SaveConfig(cfg),
  fetchModels: (): Promise<string[]> => getApp().FetchModels(),
  testModel: (model: string): Promise<TestResult> => getApp().TestModel(model),
  getLogs: (): Promise<RequestLog[]> => getApp().GetLogs(),
  clearLogs: (): Promise<void> => getApp().ClearLogs(),
  getCCSwitchInfo: (): Promise<CCSwitchInfo> => getApp().GetCCSwitchInfo(),
  checkAntigravityImages: (): Promise<AntigravityImageStatus> => getApp().CheckAntigravityImages(),
  configureAntigravityImages: (): Promise<AntigravityImageStatus> => getApp().ConfigureAntigravityImages(),
};

export function onWailsEvent<T>(eventName: string, handler: (payload: T) => void): () => void {
  const rt = window.runtime;
  if (!rt?.EventsOn) {
    return () => {};
  }
  return rt.EventsOn(eventName, (data: unknown) => {
    handler(data as T);
  });
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (window.runtime?.ClipboardSetText) {
      const ok = await window.runtime.ClipboardSetText(text);
      if (ok) return true;
    }
  } catch {
    // fall through to browser clipboard API
  }

  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to execCommand fallback
  }

  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function formatError(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  if (err && typeof err === "object" && "message" in err) {
    return String((err as { message: unknown }).message);
  }
  return String(err);
}
