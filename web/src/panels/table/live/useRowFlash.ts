import { onScopeDispose, shallowRef } from "vue";
import type { Row } from "@/types/projection";

const FLASH_MS = 1600;
const MAX_COMPARED = 500;

function signature(row: Row): string {
  try {
    return JSON.stringify(row);
  } catch {
    return "";
  }
}

// useRowFlash marks rows that a live update (poll or watch) added or changed,
// so the grid can highlight them briefly. Only rows with a stable identity are
// compared; a refresh that changes every row is a new view, not an update.
export function useRowFlash(identity: (row: Row) => string | null) {
  const flashing = shallowRef<ReadonlySet<string>>(new Set());
  let timer: ReturnType<typeof setTimeout> | undefined;

  function compare(previous: readonly Row[], next: readonly Row[]): void {
    if (!previous.length || next.length > MAX_COMPARED) return;
    const before = new Map<string, string>();
    for (const row of previous) {
      const id = identity(row);
      if (id) before.set(id, signature(row));
    }
    const changed = new Set<string>();
    for (const row of next) {
      const id = identity(row);
      if (id && before.get(id) !== signature(row)) changed.add(id);
    }
    if (!changed.size || changed.size === next.length) return;
    flashing.value = changed;
    clearTimeout(timer);
    timer = setTimeout(() => (flashing.value = new Set()), FLASH_MS);
  }

  function isFlashing(row: Row): boolean {
    const id = identity(row);
    return id !== null && flashing.value.has(id);
  }

  onScopeDispose(() => clearTimeout(timer));
  return { compare, isFlashing };
}
