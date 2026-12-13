import { effectScope, ref, watch, type Ref } from "vue";
import { useEventListener } from "@vueuse/core";
import { useAuthStore } from "../stores/auth";
import { registerSessionCleanup } from "../stores/session";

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

// A browser-wide key from before the value belonged to a user. The first user
// to sign in takes it over (`read` picks their part, or nothing), and it is
// removed either way.
export interface LegacyKey<T> {
  key: string;
  read(value: unknown, userId: string): T | undefined;
}

function adopt<T>(legacy: LegacyKey<T>, userId: string, own: string): void {
  try {
    const raw = localStorage.getItem(legacy.key);
    if (raw === null) return;
    localStorage.removeItem(legacy.key);
    if (localStorage.getItem(own) !== null) return;
    const value = legacy.read(JSON.parse(raw) as unknown, userId);
    if (value !== undefined) localStorage.setItem(own, JSON.stringify(value));
  } catch {
    // Unreadable or storage disabled: start fresh.
  }
}

function load<T>(storageKey: string, initial: T): T {
  try {
    const raw = localStorage.getItem(storageKey);
    if (raw !== null) return JSON.parse(raw) as T;
  } catch {
    // Unreadable or storage disabled: use the default.
  }
  return structuredClone(initial);
}

interface Entry {
  auth: ReturnType<typeof useAuthStore>;
  value: Ref<unknown>;
}

// One value per key, shared by every caller, so two panels showing the same
// preference stay in step.
const entries = new Map<string, Entry>();

function track<T>(
  auth: Entry["auth"],
  key: string,
  initial: T,
  legacy?: LegacyKey<T>,
): Ref<T> {
  const value = ref(structuredClone(initial)) as Ref<T>;
  let storageKey: string | null = null;
  let loading = false;
  const reload = (userId: string) => {
    loading = true;
    storageKey = userId ? userStorageKey(userId, key) : null;
    value.value = storageKey
      ? load(storageKey, initial)
      : structuredClone(initial);
    loading = false;
  };
  effectScope(true).run(() => {
    watch(
      () => auth.user?.id ?? "",
      (userId) => {
        if (userId) {
          purgeUserStorage(userId);
          if (legacy) adopt(legacy, userId, userStorageKey(userId, key));
        }
        reload(userId);
      },
      { immediate: true, flush: "sync" },
    );
    watch(
      value,
      (next) => {
        if (loading || !storageKey) return;
        try {
          localStorage.setItem(storageKey, JSON.stringify(next));
        } catch {
          // Storage full or disabled: the value lives for this page only.
        }
      },
      { deep: true, flush: "sync" },
    );
    useEventListener(window, "storage", (event: StorageEvent) => {
      if (storageKey && event.key === storageKey) reload(auth.user?.id ?? "");
    });
  });
  return value;
}

// A preference kept in localStorage for the signed-in user only. Each user
// reads and writes their own key; signing out removes every user's saved
// preferences, and a different user signing in removes the previous one's, so
// a shared browser never shows one user's choices (or the connection ids in
// them) to the next. While nobody is signed in the value is the default and
// nothing is saved.
export function useUserStorage<T>(
  key: string,
  initial: T,
  legacy?: LegacyKey<T>,
): Ref<T> {
  const auth = useAuthStore();
  registerSessionCleanup("userStorage", () => purgeUserStorage());
  let entry = entries.get(key);
  if (!entry || entry.auth !== auth) {
    entry = { auth, value: track(auth, key, initial, legacy) };
    entries.set(key, entry);
  }
  return entry.value as Ref<T>;
}
