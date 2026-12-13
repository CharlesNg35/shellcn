import type { RemoteDesktopPanelConfig } from "@/types/projection";

export type RemoteDesktopStatus =
  | "connecting"
  | "ready"
  | "disconnected"
  | "connection-lost"
  | "auth-failed"
  | "credentials-required"
  | "error";

// How the remote framebuffer maps onto the panel: scaled to fit, shown at
// native size with scrollbars, or resized remotely to match the panel.
export type ScaleMode = "fit" | "actual" | "remote";

// Picture quality versus bandwidth, mapped to the RFB quality and compression
// levels the client requests.
export type QualityPreset = "high" | "balanced" | "low";

// One key of a combination: the X11 keysym plus the physical key code.
export interface KeyStroke {
  keysym: number;
  code: string | null;
}

export interface RemoteDesktopHooks {
  status(status: RemoteDesktopStatus): void;
  error(message: string): void;
  clipboard?(text: string): void;
  // The WebSocket close code, reported before the final status.
  closed?(code: number): void;
}

export interface RemoteDesktopConnectOptions {
  target: HTMLElement;
  url: string;
  config: Partial<RemoteDesktopPanelConfig>;
  hooks: RemoteDesktopHooks;
  signal?: AbortSignal;
}

export interface RemoteDesktopStats {
  bytesReceived: number;
  width: number;
  height: number;
}

export interface RemoteDesktopSession {
  disconnect(): void;
  setPaused(paused: boolean): void;
  setViewOnly(viewOnly: boolean): void;
  setScaleMode(mode: ScaleMode): void;
  setQuality(preset: QualityPreset): void;
  sendCombo(keys: KeyStroke[]): void;
  typeText(text: string): void;
  sendClipboard(text: string): void;
  focus(): void;
  blur(): void;
  stats(): RemoteDesktopStats;
}
