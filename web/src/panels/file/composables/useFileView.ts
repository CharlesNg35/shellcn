import { computed, ref, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { FileEntry } from "@/types/projection";
import { isHidden, sortEntries, type FileSortKey } from "../fileTypes";

export interface FileSortState {
  key: FileSortKey;
  dir: "asc" | "desc";
}

export function useFileView(entries: Ref<FileEntry[]>) {
  const filter = ref("");
  const sort = useLocalStorage<FileSortState>("shellcn.files.sort", {
    key: "name",
    dir: "asc",
  });
  const sortKey = computed({
    get: () => sort.value.key,
    set: (key: FileSortKey) => (sort.value = { ...sort.value, key }),
  });
  const sortDir = computed({
    get: () => sort.value.dir,
    set: (dir: "asc" | "desc") => (sort.value = { ...sort.value, dir }),
  });
  const showHidden = useLocalStorage("shellcn.files.showHidden", false);

  // Picking the sorted column again flips its direction; a new column starts
  // ascending, except dates and sizes, where the largest/newest come first.
  function sortBy(key: FileSortKey): void {
    if (sort.value.key === key) {
      sortDir.value = sort.value.dir === "asc" ? "desc" : "asc";
      return;
    }
    sort.value = {
      key,
      dir: key === "size" || key === "modified" ? "desc" : "asc",
    };
  }

  const visible = computed(() =>
    showHidden.value
      ? entries.value
      : entries.value.filter((e) => !isHidden(e)),
  );
  const hiddenCount = computed(() =>
    showHidden.value ? 0 : entries.value.length - visible.value.length,
  );
  const sorted = computed(() =>
    sortEntries(visible.value, sortKey.value, sortDir.value),
  );
  const filtered = computed(() => {
    const term = filter.value.trim().toLowerCase();
    if (!term) return sorted.value;
    return sorted.value.filter((e) => e.name.toLowerCase().includes(term));
  });
  const emptyText = computed(() => {
    if (filter.value.trim()) return "No items match your filter.";
    if (hiddenCount.value)
      return `Only hidden items here (${hiddenCount.value}). Show hidden files to see them.`;
    return "This folder is empty.";
  });

  return {
    filter,
    sortKey,
    sortDir,
    sortBy,
    showHidden,
    hiddenCount,
    filtered,
    emptyText,
  };
}
