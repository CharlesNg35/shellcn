import { computed, ref, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";

export function useFileSelection(visible: Ref<FileEntry[]>) {
  const paths = ref<Set<string>>(new Set());

  const count = computed(() => paths.value.size);
  const hasSelection = computed(() => count.value > 0);
  const entries = computed(() =>
    visible.value.filter((e) => paths.value.has(e.path)),
  );
  const allSelected = computed(
    () =>
      visible.value.length > 0 &&
      visible.value.every((e) => paths.value.has(e.path)),
  );

  function toggle(entry: FileEntry): void {
    const next = new Set(paths.value);
    if (next.has(entry.path)) next.delete(entry.path);
    else next.add(entry.path);
    paths.value = next;
  }

  function toggleAll(): void {
    paths.value = allSelected.value
      ? new Set()
      : new Set(visible.value.map((e) => e.path));
  }

  function clear(): void {
    paths.value = new Set();
  }

  return {
    paths,
    count,
    hasSelection,
    entries,
    allSelected,
    toggle,
    toggleAll,
    clear,
  };
}
