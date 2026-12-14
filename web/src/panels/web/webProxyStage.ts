import { openProxySession } from "@/api/proxy";
import { KEEP_ALIVE_WEB_PROXY_PANELS_MAX } from "@/stores/sessionLimits";
import { registerSessionCleanup } from "@/stores/session";
import type {
  ResourceIdentity,
  Row,
  WebProxyCapability,
  WebProxyPanelConfig,
} from "@/types/projection";
import {
  createStageRegistry,
  stageOverlayStyle,
  type StageState,
} from "../shared/stageRegistry";

export interface WebProxyPanelHandle {
  key: string;
  connectionId: string;
  config: WebProxyPanelConfig;
  resource?: ResourceIdentity | null;
  record?: Row | null;
}

export interface WebProxyStageEntry extends WebProxyPanelHandle, StageState {
  src: string;
  loaded: boolean;
  error: string | null;
  reloadToken: number;
  generation: number;
}

const stage = createStageRegistry<WebProxyPanelHandle, WebProxyStageEntry>({
  max: KEEP_ALIVE_WEB_PROXY_PANELS_MAX,
  signature: panelSignature,
  create: (handle, state) => ({
    ...handle,
    ...state,
    src: "",
    loaded: false,
    error: null,
    reloadToken: 0,
    generation: 0,
  }),
  rebuild,
});

export const webProxyStageEntries = stage.list;
export const registerWebProxyPanel = stage.register;
export const deactivateWebProxyPanel = stage.deactivate;
export const unregisterWebProxyPanel = stage.unregister;
export const updateWebProxyPanelRect = stage.updateRect;
export const disposeWebProxyStage = stage.clear;
export const disposeWebProxyConnection = stage.disposeConnection;

export function activateWebProxyPanel(key: string): void {
  stage.activate(key);
}

export function markWebProxyPanelLoaded(key: string): void {
  const entry = stage.get(key);
  if (entry) entry.loaded = true;
}

export function reloadWebProxyPanel(key: string): void {
  const entry = stage.touch(key);
  if (entry) rebuild(entry);
}

registerSessionCleanup("webProxyStage", disposeWebProxyStage);

export function webProxyStageEntryStyle(
  entry: WebProxyStageEntry,
): Record<string, string> {
  return stageOverlayStyle(
    entry.rect,
    Boolean(entry.active && entry.rect && entry.src && !entry.error),
  );
}

// The proxied app is served from its own origin, so it keeps that origin
// (modules, fetch, storage and service workers work) without reaching the app.
export function webProxySandboxPolicy(config: WebProxyPanelConfig): string {
  const tokens = [
    "allow-scripts",
    "allow-same-origin",
    "allow-forms",
    "allow-modals",
  ];
  if (hasCapability(config, "downloads")) tokens.push("allow-downloads");
  if (hasCapability(config, "popups"))
    tokens.push("allow-popups", "allow-popups-to-escape-sandbox");
  return tokens.join(" ");
}

export function webProxyAllowPolicy(
  config: WebProxyPanelConfig,
): string | undefined {
  const policies: string[] = [];
  if (hasCapability(config, "clipboard"))
    policies.push("clipboard-read", "clipboard-write");
  if (hasCapability(config, "fullscreen")) policies.push("fullscreen");
  return policies.length ? policies.join("; ") : undefined;
}

export function webProxyAriaLabel(config: WebProxyPanelConfig): string {
  return config.ariaLabel?.trim() || "Proxied web surface";
}

/** Opens a fresh proxy-origin link for the panel; each link works once. */
export function webProxyFrameURL(
  connectionId: string,
  config: WebProxyPanelConfig,
): Promise<string> | null {
  const path = normalizeProxyPath(config.path);
  if (!path) return null;
  return openProxySession(connectionId, path);
}

export function normalizeProxyPath(path?: string): string | null {
  const raw = path?.trim() || "/";
  if (!raw.startsWith("/") || raw.startsWith("//") || raw.startsWith("/\\")) {
    return null;
  }
  try {
    const parsed = new URL(raw, "https://shellcn.local");
    if (parsed.origin !== "https://shellcn.local") return null;
    return `${parsed.pathname}${parsed.search}${parsed.hash}` || "/";
  } catch {
    return null;
  }
}

function rebuild(entry: WebProxyStageEntry): void {
  entry.loaded = false;
  entry.error = null;
  entry.src = "";
  const generation = ++entry.generation;
  const pending = webProxyFrameURL(entry.connectionId, entry.config);
  if (!pending) {
    entry.error = "This panel declares an invalid proxy path.";
    return;
  }
  pending.then(
    (src) => {
      if (entry.generation !== generation) return;
      entry.src = src;
      entry.reloadToken += 1;
    },
    (e: unknown) => {
      if (entry.generation !== generation) return;
      entry.error =
        e instanceof Error && e.message
          ? `Could not open this app: ${e.message}`
          : "Could not open this app.";
    },
  );
}

function hasCapability(
  config: WebProxyPanelConfig,
  capability: WebProxyCapability,
): boolean {
  return new Set(config.capabilities ?? []).has(capability);
}

function panelSignature(handle: WebProxyPanelHandle): string {
  return JSON.stringify({
    connectionId: handle.connectionId,
    config: handle.config,
    resource: handle.resource,
    record: handle.record,
  });
}
