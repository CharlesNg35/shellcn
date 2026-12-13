import type { Ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { parentPath, type useDirectoryListing } from "./useDirectoryListing";
import type { useFolderHistory } from "./useFolderHistory";

type HistoryMove = "push" | "replace";

export interface FileNavigationOptions {
  listing: ReturnType<typeof useDirectoryListing>;
  history: ReturnType<typeof useFolderHistory>;
  // Runs a step only once unsaved edits are dealt with.
  guard: (step: () => Promise<void> | void) => Promise<unknown>;
  canList: () => boolean;
  focus: (path?: string) => void;
  cwd: Ref<string>;
}

// Moving between folders: open, up, back and forward, each recorded so the
// next back/forward knows where to go.
export function useFileNavigation(options: FileNavigationOptions) {
  const { listing, history, guard, cwd } = options;

  async function loadList(path: string, move: HistoryMove = "push") {
    if (!options.canList()) return;
    const from = cwd.value;
    await listing.load(path);
    if (listing.error.value) return;
    if (move === "push") history.visit(from, cwd.value);
    history.remember(cwd.value);
  }

  function go(path: string): Promise<unknown> {
    return guard(() => loadList(path));
  }

  function openFolder(entry: FileEntry): Promise<unknown> {
    return guard(async () => {
      await loadList(entry.path);
      options.focus();
    });
  }

  function up(): Promise<unknown> {
    if (cwd.value === "/") return Promise.resolve();
    const left = cwd.value.replace(/\/+$/, "");
    return guard(async () => {
      await loadList(parentPath(left));
      options.focus(left);
    });
  }

  function back(): Promise<unknown> {
    return guard(async () => {
      const left = cwd.value;
      const target = history.takeBack();
      if (target === undefined) return;
      await loadList(target, "replace");
      options.focus(left);
    });
  }

  function forward(): Promise<unknown> {
    return guard(async () => {
      const target = history.takeForward();
      if (target === undefined) return;
      await loadList(target, "replace");
      options.focus();
    });
  }

  // A fresh start (a new connection, a changed control) forgets the trail.
  function restart(path: string): Promise<void> {
    history.reset();
    return loadList(path, "replace");
  }

  return { loadList, go, openFolder, up, back, forward, restart };
}
