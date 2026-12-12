import { api } from "./client";

const PROXY_PATH = /^\/api\/connections\/([^/?#]+)\/proxy(\/[^#]*)?$/;

/**
 * Mints the one-time link that opens a connection's proxied app on the proxy
 * origin. `path` is the target inside the connection's proxy.
 */
export async function openProxySession(
  connectionId: string,
  path = "/",
): Promise<string> {
  const { url } = await api.post<{ url: string }>(
    `/connections/${encodeURIComponent(connectionId)}/proxy-session`,
    { path },
  );
  return url;
}

/**
 * Resolves a URL a plugin returned for the browser: a connection proxy path is
 * exchanged for a proxy-origin link, anything else is returned unchanged.
 */
export async function resolveBrowserURL(raw: string): Promise<string> {
  const match = PROXY_PATH.exec(raw);
  if (!match) return raw;
  return openProxySession(decodeURIComponent(match[1]), match[2] || "/");
}
