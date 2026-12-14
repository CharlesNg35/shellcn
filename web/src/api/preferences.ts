import { api, type RequestOptions } from "./client";

// A per-user value kept on the server, so it follows the user across browsers
// and nobody else sees it. Values are plain text: UI choices, never secrets.
// Keys are a lowercase namespace plus dot-separated parts (`dashboard.main`).
// A value kept on a connection needs access to it and is deleted with the
// connection.
export interface ServerPreference<T = unknown> {
  key: string;
  value: T;
  updatedAt: string;
}

export interface PreferenceScope {
  connectionId?: string;
}

function base(scope: PreferenceScope): string {
  return scope.connectionId
    ? `/connections/${encodeURIComponent(scope.connectionId)}/preferences`
    : "/me/preferences";
}

function path(key: string, scope: PreferenceScope): string {
  return `${base(scope)}/${encodeURIComponent(key)}`;
}

// Resolves to undefined when the key was never saved. It reads through the
// prefix list, which answers 200 either way, so an unsaved key is not a failed
// request in the browser console.
export async function getPreference<T>(
  key: string,
  scope: PreferenceScope = {},
): Promise<ServerPreference<T> | undefined> {
  const items = await listPreferences<T>(key, scope);
  return items.find((item) => item.key === key);
}

export async function listPreferences<T = unknown>(
  prefix = "",
  scope: PreferenceScope = {},
): Promise<ServerPreference<T>[]> {
  const query = prefix ? `?prefix=${encodeURIComponent(prefix)}` : "";
  const res = await api.get<{ items: ServerPreference<T>[] }>(
    base(scope) + query,
  );
  return res.items;
}

export function setPreference<T>(
  key: string,
  value: T,
  scope: PreferenceScope = {},
  options?: RequestOptions,
): Promise<ServerPreference<T>> {
  return api.put<ServerPreference<T>>(path(key, scope), { value }, options);
}

export function deletePreference(
  key: string,
  scope: PreferenceScope = {},
): Promise<void> {
  return api.del<void>(path(key, scope));
}
