export const USER_STORAGE_PREFIX = "shellcn.user.";

export function userStorageKey(userId: string, key: string): string {
  return `${USER_STORAGE_PREFIX}${userId}:${key}`;
}

// Removes saved preferences of every user except `keep` (all when omitted).
export function purgeUserStorage(keep?: string): void {
  const own = keep ? `${USER_STORAGE_PREFIX}${keep}:` : null;
  try {
    const doomed: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (key?.startsWith(USER_STORAGE_PREFIX) && !(own && key.startsWith(own)))
        doomed.push(key);
    }
    for (const key of doomed) localStorage.removeItem(key);
  } catch {
    // Storage disabled: nothing was saved.
  }
}
