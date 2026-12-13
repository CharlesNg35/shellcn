import type {
  RemoteDesktopConnectOptions,
  RemoteDesktopSession,
} from "./types";

// Loads the viewer while the stream ticket is requested, so first paint does
// not wait for both in turn.
export function preloadRemoteDesktop(): void {
  void import("./novncClient").catch(() => undefined);
  void import("@novnc/novnc").catch(() => undefined);
}

// Protocol adapters stay server-side; the browser receives an RFB stream.
export async function connectRemoteDesktop(
  options: RemoteDesktopConnectOptions,
): Promise<RemoteDesktopSession> {
  const { connectNoVNCDesktop } = await import("./novncClient");
  return connectNoVNCDesktop(options);
}

export type { RemoteDesktopSession, RemoteDesktopStatus } from "./types";
