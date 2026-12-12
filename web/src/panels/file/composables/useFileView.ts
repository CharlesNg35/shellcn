import { computed, ref, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { sortEntries, type FileSortKey } from "../fileTypes";

export function useFileView(entries: Ref<FileEntry[]>) {
  const filter = ref("");
  const sortKey = ref<FileSortKey>("name");
  const sortDir = ref<"asc" | "desc">("asc");

  const sorted = computed(() =>
    sortEntries(entries.value, sortKey.value, sortDir.value),
  );
  const filtered = computed(() => {
    const term = filter.value.trim().toLowerCase();
    if (!term) return sorted.value;
    return sorted.value.filter((e) => e.name.toLowerCase().includes(term));
  });
  const emptyText = computed(() =>
    filter.value.trim()
      ? "No items match your filter."
      : "This folder is empty.",
  );

  return { filter, sortKey, sortDir, filtered, emptyText };
}
