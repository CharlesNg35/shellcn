import type {
  RemoteDesktopConnectOptions,
  RemoteDesktopSession,
} from "./types";
import { gateFrameRequests } from "./frameGate";

interface RfbLike {
  scaleViewport: boolean;
  clipViewport: boolean;
  resizeSession: boolean;
  background: string;
  focus?: () => void;
  disconnect(): void;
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
  socket.addEventListener("close", (ev) => {
    if (ev.reason) hooks.error(ev.reason);
  });

  const rfb = new RFB(target, socket, {
    shared: true,
    repeaterID: config.repeaterID,
  });

  rfb.scaleViewport = true;
  rfb.clipViewport = false;
  rfb.resizeSession = config.resize ?? false;
  rfb.background = "#000";

  rfb.addEventListener("connect", () => {
    frameGate.arm();
    hooks.status("ready");
    rfb.focus?.();
  });
  rfb.addEventListener("disconnect", (event) => {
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

  return {
    disconnect() {
      rfb.disconnect();
    },
    setPaused(paused) {
      frameGate.setPaused(paused);
    },
  };
}
