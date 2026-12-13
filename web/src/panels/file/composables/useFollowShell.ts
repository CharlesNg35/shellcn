import { computed, ref, watch, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { ResourceIdentity } from "@/types/projection";
import {
  folderKey,
  isLocalFolder,
  useShellFolderStore,
} from "@/stores/shellFolders";

export interface FollowShellOptions {
  connectionId: () => string;
  resource: () => ResourceIdentity | null | undefined;
  cwd: Ref<string>;
  go: (path: string) => unknown;
  // False while the pane must not move: unsaved edits, an open dialog.
  canMove: () => boolean;
}

// useFollowShell lets a file pane follow the folder a terminal on the same
// connection and resource reports. It is offered once a shell has reported
// one, and the pane opts in. A report from another machine (a nested ssh)
// pauses following, since its path is not on this file system; the latest
// report waits while the pane is busy and is applied once it is idle.
export function useFollowShell(o: FollowShellOptions) {
  const store = useShellFolderStore();
  const report = computed(
    () => store.folders.get(folderKey(o.connectionId(), o.resource())) ?? null,
  );
  const reported = computed(() => report.value !== null);
  const folder = computed(() =>
    report.value && isLocalFolder(report.value) ? report.value.path : null,
  );
  const remoteHost = computed(() =>
    report.value && !isLocalFolder(report.value) ? report.value.host : null,
  );
  const following = ref(false);

  function sync(): void {
    const path = folder.value;
    if (!following.value || !path || path === o.cwd.value || !o.canMove())
      return;
    void o.go(path);
  }
  watch([folder, following], sync);
  watch(o.canMove, (idle) => {
    if (idle) sync();
  });

  const hintSeen = useLocalStorage("shellcn.files.followTerminalHint", false);
  const hint = computed(
    () => reported.value && !following.value && !hintSeen.value,
  );
  watch(following, (on) => {
    if (on) hintSeen.value = true;
  });
  function dismissHint(): void {
    hintSeen.value = true;
  }

  return { folder, remoteHost, reported, following, hint, dismissHint };
}
