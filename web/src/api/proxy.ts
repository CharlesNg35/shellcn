import { api } from "./client";

const PROXY_PATH = /^\/api\/connections\/([^/?#]+)\/proxy(\/[^#]*)?$/;

/** Where to open a connection's proxied app, and the code to hand it. */
export interface ProxyOpening {
  url: string;
  code: string;
}

/** A URL to open for the user; `code` is set when it is a proxy opening. */
export interface BrowserTarget {
  url: string;
  code?: string;
}

/**
 * Mints the one-time code that opens a connection's proxied app on the proxy
 * origin. The code is not in the URL: the window that opens `url` must hand
 * it over (see handOverProxyCode). `path` is the target inside the proxy.
 */
export function openProxySession(
  connectionId: string,
  path = "/",
): Promise<ProxyOpening> {
  return api.post<ProxyOpening>(
    `/connections/${encodeURIComponent(connectionId)}/proxy-session`,
    { path },
  );
}

/**
 * Resolves a URL a plugin returned for the browser: a connection proxy path
 * becomes a proxy opening, anything else is returned unchanged.
 */
export async function resolveBrowserURL(raw: string): Promise<BrowserTarget> {
  const match = PROXY_PATH.exec(raw);
  if (!match) return { url: raw };
  return openProxySession(decodeURIComponent(match[1]), match[2] || "/");
}
