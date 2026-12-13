import { computed, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";
import { formatBytes } from "@/lib/format";

function bytes(list: FileEntry[]): number {
  let total = 0;
  for (const e of list) if (!e.isDir) total += e.size ?? 0;
  return total;
}

// Totals for the status bar: the size of what is shown and of what is checked.
export function useFileStats(
  shown: Ref<FileEntry[]>,
  selected: Ref<FileEntry[]>,
) {
  const shownSize = computed(() => formatBytes(bytes(shown.value)));
  const selectionLabel = computed(() => {
    const n = selected.value.length;
    if (!n) return "";
    return `${n} selected (${formatBytes(bytes(selected.value))})`;
  });
  return { shownSize, selectionLabel };
}
