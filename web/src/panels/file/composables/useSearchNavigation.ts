import { nextTick, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { isHidden } from "../fileTypes";
import { parentPath } from "./useDirectoryListing";
import type { useFileNavigation } from "./useFileNavigation";
import type { useFileSearch } from "./useFileSearch";
import type { useFileView } from "./useFileView";

export interface SearchNavigationOptions {
  search: ReturnType<typeof useFileSearch>;
  nav: ReturnType<typeof useFileNavigation>;
  view: ReturnType<typeof useFileView>;
  entries: Ref<FileEntry[]>;
  cwd: Ref<string>;
  guard: (step: () => Promise<void> | void) => Promise<unknown>;
  select: (entry: FileEntry) => Promise<void>;
  focus: (path?: string) => void;
  focusActive: () => void;
}

// Running a subfolder search and leaving it: a folder hit opens, a file hit
// is shown selected in its folder.
export function useSearchNavigation(o: SearchNavigationOptions) {
  function start(term: string): void {
    void o.search.run(term, o.cwd.value);
  }

  function close(): void {
    o.search.close();
    void nextTick(o.focusActive);
  }

  async function open(entry: FileEntry): Promise<void> {
    o.search.close();
    o.view.filter.value = "";
    await o.nav.openFolder(entry);
  }

  async function reveal(entry: FileEntry): Promise<void> {
    await o.guard(async () => {
      o.search.close();
      await o.nav.loadList(parentPath(entry.path));
      if (isHidden(entry)) o.view.showHidden.value = true;
      const found = o.entries.value.find((e) => e.path === entry.path);
      if (!found) return;
      await o.select(found);
      await nextTick();
      o.focus(found.path);
    });
  }

  return { start, close, open, reveal };
}
