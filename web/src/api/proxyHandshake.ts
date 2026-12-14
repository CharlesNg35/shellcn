const READY = "shellcn.proxy-auth.ready";
const CODE = "shellcn.proxy-auth.code";

// A proxy code lives 30 seconds on the server; waiting longer is pointless.
export const PROXY_HANDSHAKE_MS = 30_000;

/**
 * Hands a proxy code to the handshake page in a window this app opened. It
 * answers once, and only a "ready" whose source is exactly that window and
 * whose origin is the proxy origin of `url`; the code is posted to that origin
 * alone. Returns a function that stops waiting.
 */
export function handOverProxyCode(
  target: () => Window | null | undefined,
  url: string,
  code: string,
): () => void {
  const origin = new URL(url).origin;
  let stopped = false;
  const timer = setTimeout(stop, PROXY_HANDSHAKE_MS);
  function stop(): void {
    if (stopped) return;
    stopped = true;
    clearTimeout(timer);
    window.removeEventListener("message", onMessage);
  }
  function onMessage(event: MessageEvent): void {
    const win = target();
    if (!win || event.source !== win || event.origin !== origin) return;
    if ((event.data as { type?: unknown } | null)?.type !== READY) return;
    stop();
    win.postMessage({ type: CODE, code }, origin);
  }
  window.addEventListener("message", onMessage);
  return stop;
}

/**
 * Opens a browser target in a new tab. A proxy opening keeps its opener only
 * for the handshake: the handshake page drops it before loading the proxied
 * app. Anything else opens without an opener or referrer.
 */
export function openInNewTab(target: { url: string; code?: string }): void {
  if (!target.code) {
    window.open(target.url, "_blank", "noopener,noreferrer");
    return;
  }
  const tab = window.open(target.url, "_blank");
  if (tab) handOverProxyCode(() => tab, target.url, target.code);
}
