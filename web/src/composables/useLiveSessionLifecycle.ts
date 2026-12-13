import { onScopeDispose, watch } from "vue";
import { useEventListener, watchDebounced } from "@vueuse/core";
import { useAuthStore } from "../stores/auth";
import { useDockStore } from "../stores/dock";
import { onLifecycleNotice } from "../stores/lifecycleNotices";
import { registerSessionCleanup } from "../stores/session";
import { useWorkspaceStore } from "../stores/workspace";
import {
  WORKSPACE_STORAGE_PREFIX,
  parseWorkspaceSnapshot,
  snapshotWorkspace,
  workspaceStorageKey,
} from "../stores/workspacePersistence";
import { useNotify } from "./useNotify";

const SAVE_DEBOUNCE_MS = 400;

function storage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

// A browser keeps at most the signed-in user's workspace: one left by another
// user (e.g. after their session expired) is removed when someone signs in.
function forgetOtherUsers(userId: string): void {
  const store = storage();
  if (!store) return;
  const own = workspaceStorageKey(userId);
  try {
    const stale: string[] = [];
    for (let i = 0; i < store.length; i += 1) {
      const key = store.key(i);
      if (key?.startsWith(WORKSPACE_STORAGE_PREFIX) && key !== own) {
        stale.push(key);
      }
    }
    for (const key of stale) store.removeItem(key);
  } catch {
    /* storage unavailable: nothing was saved */
  }
}

function forget(userId: string | undefined): void {
  if (!userId) return;
  try {
    storage()?.removeItem(workspaceStorageKey(userId));
  } catch {
    /* storage unavailable: nothing was saved */
  }
}

// App-shell wiring for the live-panel lifecycle: lifecycle notices (evicted
// sessions, auto-closed tabs) become toasts, and the open tabs and dock survive
// a reload. Restored tabs are only mounted, and so only reconnect, once shown.
// The saved workspace is removed on sign-out and when another user signs in on
// the same browser; an expired session keeps it for the same user's return.
export function useLiveSessionLifecycle(): void {
  const auth = useAuthStore();
  const ws = useWorkspaceStore();
  const dock = useDockStore();
  const notify = useNotify();

  const stop = onLifecycleNotice((notice) =>
    notify.warn(notice.summary, notice.detail),
  );
  onScopeDispose(stop);

  let lastUserId: string | undefined;
  registerSessionCleanup("workspaceSnapshot", () => forget(lastUserId));

  watch(
    () => auth.user?.id,
    (userId) => {
      if (!userId) return;
      forgetOtherUsers(userId);
      lastUserId = userId;
      const snapshot = parseWorkspaceSnapshot(
        storage()?.getItem(workspaceStorageKey(userId)) ?? null,
      );
      if (!snapshot) return;
      ws.hydrate(snapshot.views, snapshot.layouts, snapshot.tableColumns);
      dock.hydrate(snapshot.dock);
    },
    { immediate: true },
  );

  function save(): void {
    const userId = auth.user?.id;
    if (!userId) return;
    const snapshot = snapshotWorkspace({
      views: ws.views,
      layouts: ws.layouts,
      dock: dock.states,
      tables: ws.tableStates,
    });
    try {
      storage()?.setItem(workspaceStorageKey(userId), JSON.stringify(snapshot));
    } catch {
      /* storage full or unavailable: restore is best effort */
    }
  }

  watchDebounced(
    () => [ws.views, ws.layouts, dock.states, ws.tableStates],
    save,
    { deep: true, debounce: SAVE_DEBOUNCE_MS },
  );
  // A reload inside the debounce window must not lose the latest tabs.
  useEventListener(window, "pagehide", save);
}
