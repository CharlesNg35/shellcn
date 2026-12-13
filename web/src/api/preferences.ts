import { api, ApiError } from "./client";

// A per-user value kept on the server, so it follows the user across browsers
// and nobody else sees it. Keys are a lowercase namespace plus dot-separated
// parts (`dashboard.main`). A value kept on a connection needs access to it
// and is deleted with the connection.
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

// Resolves to undefined when the key was never saved.
export async function getPreference<T>(
  key: string,
  scope: PreferenceScope = {},
): Promise<ServerPreference<T> | undefined> {
  try {
    return await api.get<ServerPreference<T>>(path(key, scope));
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return undefined;
    throw err;
  }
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
): Promise<ServerPreference<T>> {
  return api.put<ServerPreference<T>>(path(key, scope), { value });
}

export function deletePreference(
  key: string,
  scope: PreferenceScope = {},
): Promise<void> {
  return api.del<void>(path(key, scope));
}
