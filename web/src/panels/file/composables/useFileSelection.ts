import { computed, ref, watch, type Ref } from "vue";
import type { FileEntry } from "@/types/projection";

// Selection only ever holds visible entries: filtering or refreshing drops the
// rest, so the count always matches what a bulk action will touch.
export function useFileSelection(visible: Ref<FileEntry[]>) {
  const paths = ref<Set<string>>(new Set());

  const entries = computed(() =>
    visible.value.filter((e) => paths.value.has(e.path)),
  );
  const count = computed(() => entries.value.length);
  const hasSelection = computed(() => count.value > 0);
  const allSelected = computed(
    () => visible.value.length > 0 && count.value === visible.value.length,
  );

  watch(visible, (list) => {
    if (paths.value.size === 0) return;
    const shown = new Set(list.map((e) => e.path));
    const kept = [...paths.value].filter((p) => shown.has(p));
    if (kept.length !== paths.value.size) paths.value = new Set(kept);
  });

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

  function select(list: string[]): void {
    paths.value = new Set(list);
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
    select,
    clear,
  };
}
