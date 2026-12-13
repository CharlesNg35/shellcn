import type {
  KeyStroke,
  RemoteDesktopConnectOptions,
  RemoteDesktopSession,
} from "./types";
import { gateFrameRequests } from "./frameGate";
import { keysymFor, QUALITY_LEVELS } from "./keys";

interface RfbLike {
  scaleViewport: boolean;
  clipViewport: boolean;
  resizeSession: boolean;
  viewOnly: boolean;
  qualityLevel: number;
  compressionLevel: number;
  background: string;
  focus?: (options?: FocusOptions) => void;
  blur?: () => void;
  disconnect(): void;
  sendKey(keysym: number, code: string | null, down?: boolean): void;
  clipboardPasteFrom(text: string): void;
  addEventListener(type: string, listener: (e: CustomEvent) => void): void;
}

export async function connectNoVNCDesktop({
  target,
  url,
  config,
  hooks,
  signal,
}: RemoteDesktopConnectOptions): Promise<RemoteDesktopSession> {
  const mod = await import("@novnc/novnc");
  const RFB = mod.default as new (
    target: HTMLElement,
    urlOrSocket: string | WebSocket,
    opts?: Record<string, unknown>,
  ) => RfbLike;
  signal?.throwIfAborted();

  const socket = new WebSocket(url, ["binary"]);
  socket.binaryType = "arraybuffer";
  const frameGate = gateFrameRequests(socket);
  let bytesReceived = 0;
  socket.addEventListener("message", (ev: MessageEvent) => {
    if (ev.data instanceof ArrayBuffer) bytesReceived += ev.data.byteLength;
  });
  socket.addEventListener("close", (ev) => {
    hooks.closed?.(ev.code);
    if (ev.reason) hooks.error(ev.reason);
  });

  const rfb = new RFB(target, socket, {
    shared: true,
    repeaterID: config.repeaterID,
  });

  rfb.scaleViewport = true;
  rfb.clipViewport = false;
  rfb.resizeSession = config.resize ?? false;
  // The panel paints the letterbox; noVNC's own fill would hide it.
  rfb.background = "transparent";

  rfb.addEventListener("connect", () => {
    frameGate.arm();
    hooks.status("ready");
    rfb.focus?.();
  });
  let ended = false;
  rfb.addEventListener("disconnect", (event) => {
    ended = true;
    hooks.status(event.detail?.clean ? "disconnected" : "connection-lost");
  });
  rfb.addEventListener("securityfailure", (event) => {
    const reason = (event.detail as { reason?: string } | undefined)?.reason;
    hooks.error(reason || "Authentication failed.");
    hooks.status("auth-failed");
  });
  rfb.addEventListener("credentialsrequired", () => {
    hooks.status("credentials-required");
  });
  rfb.addEventListener("clipboard", (event) => {
    const text = (event.detail as { text?: string } | undefined)?.text;
    if (config.clipboard && text !== undefined) hooks.clipboard?.(text);
  });

  function press(keys: KeyStroke[]): void {
    for (const key of keys) rfb.sendKey(key.keysym, key.code, true);
    for (const key of [...keys].reverse())
      rfb.sendKey(key.keysym, key.code, false);
  }

  return {
    disconnect() {
      // noVNC logs an error when a finished session is disconnected again.
      if (!ended) rfb.disconnect();
      ended = true;
    },
    setPaused(paused) {
      frameGate.setPaused(paused);
    },
    setViewOnly(viewOnly) {
      rfb.viewOnly = viewOnly;
    },
    setScaleMode(mode) {
      rfb.scaleViewport = mode !== "actual";
      rfb.clipViewport = false;
      rfb.resizeSession = mode === "remote" && Boolean(config.resize);
    },
    setQuality(preset) {
      const levels = QUALITY_LEVELS[preset];
      rfb.qualityLevel = levels.quality;
      rfb.compressionLevel = levels.compression;
    },
    sendCombo(keys) {
      if (!rfb.viewOnly) press(keys);
    },
    typeText(text) {
      if (rfb.viewOnly) return;
      for (const char of text.replace(/\r\n?/g, "\n")) {
        const keysym = keysymFor(char);
        if (keysym !== null) rfb.sendKey(keysym, null);
      }
    },
    sendClipboard(text) {
      if (config.clipboard && !rfb.viewOnly) rfb.clipboardPasteFrom(text);
    },
    focus() {
      rfb.focus?.({ preventScroll: true });
    },
    blur() {
      rfb.blur?.();
    },
    stats() {
      const canvas = target.querySelector("canvas");
      return {
        bytesReceived,
        width: canvas?.width ?? 0,
        height: canvas?.height ?? 0,
      };
    },
  };
}
