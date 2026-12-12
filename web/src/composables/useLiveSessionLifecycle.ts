import { onScopeDispose, watch } from "vue";
import { watchDebounced } from "@vueuse/core";
import { useAuthStore } from "../stores/auth";
import { useDockStore } from "../stores/dock";
import { onLifecycleNotice } from "../stores/lifecycleNotices";
import { useWorkspaceStore } from "../stores/workspace";
import {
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

// App-shell wiring for the live-panel lifecycle: lifecycle notices (evicted
// sessions, auto-closed tabs) become toasts, and the open tabs and dock survive
// a reload. Restored tabs are only mounted, and so only reconnect, once shown.
export function useLiveSessionLifecycle(): void {
  const auth = useAuthStore();
  const ws = useWorkspaceStore();
  const dock = useDockStore();
  const notify = useNotify();

  const stop = onLifecycleNotice((notice) =>
    notify.warn(notice.summary, notice.detail),
  );
  onScopeDispose(stop);

  watch(
    () => auth.user?.id,
    (userId) => {
      if (!userId) return;
      const snapshot = parseWorkspaceSnapshot(
        storage()?.getItem(workspaceStorageKey(userId)) ?? null,
      );
      if (!snapshot) return;
      ws.hydrate(snapshot.views, snapshot.layouts);
      dock.hydrate(snapshot.dock);
    },
    { immediate: true },
  );

  watchDebounced(
    () => [ws.views, ws.layouts, dock.states],
    () => {
      const userId = auth.user?.id;
      if (!userId) return;
      const snapshot = snapshotWorkspace({
        views: ws.views,
        layouts: ws.layouts,
        dock: dock.states,
      });
      try {
        storage()?.setItem(
          workspaceStorageKey(userId),
          JSON.stringify(snapshot),
        );
      } catch {
        /* storage full or unavailable: restore is best effort */
      }
    },
    { deep: true, debounce: SAVE_DEBOUNCE_MS },
  );
}
