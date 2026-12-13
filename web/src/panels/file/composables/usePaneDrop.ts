import { computed, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { parentPath } from "./useDirectoryListing";
import type { FileActions } from "./useFileActions";
import { readFileDrag } from "./useFileDrag";
import type { FileRoutes } from "./useFileRoutes";

export interface PaneDropOptions {
  routes: FileRoutes;
  actions: FileActions;
  cwd: Ref<string>;
  scopeKey: () => string;
  urlFor: (entry: FileEntry) => string;
  peerCwd: () => string | undefined;
  selectedPaths: () => string[];
  focusList: () => void;
}

// Moving entries between folders and panes: by dragging, or with the
// selection bar's "to other pane" buttons.
export function usePaneDrop(o: PaneDropOptions) {
  // The same scope means the same connection and browse root, so a path means
  // the same thing on both sides of a drag.
  const dragScope = computed(
    () => `${o.scopeKey()}|${JSON.stringify(o.routes.baseParams())}`,
  );

  function downloadUrl(entry: FileEntry): string | undefined {
    return o.routes.download.value ? o.urlFor(entry) : undefined;
  }

  // A drop on the list's empty space, rather than on a folder row, moves into
  // the folder on screen, which is how the other pane receives.
  function onListDrop(event: DragEvent): void {
    const data = readFileDrag(event);
    if (!data || data.scope !== dragScope.value || !o.routes.canMove.value)
      return;
    const paths = data.paths.filter((p) => parentPath(p) !== o.cwd.value);
    if (!paths.length) return;
    event.preventDefault();
    event.stopPropagation();
    void o.actions.moveInto(paths, o.cwd.value);
  }

  // The selection bar that held the button may go away, so focus returns to
  // the list rather than dropping to the page.
  async function toPeer(kind: "move" | "copy"): Promise<void> {
    const dest = o.peerCwd();
    if (dest) await o.actions.moveInto(o.selectedPaths(), dest, kind);
    o.focusList();
  }

  return { dragScope, downloadUrl, onListDrop, toPeer };
}
