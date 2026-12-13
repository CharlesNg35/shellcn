import { computed, type MaybeRefOrGetter, type Ref, toValue } from "vue";
import { useElementSize } from "@vueuse/core";

// balancedColumns fits count tiles of at least minWidth into width so every
// row holds the same number (6 tiles: one row of 6, or 3+3, never 5+1).
export function balancedColumns(
  count: number,
  width: number,
  minWidth: number,
  gap: number,
): number {
  if (count <= 0) return 1;
  const fit = Math.max(1, Math.floor((width + gap) / (minWidth + gap)));
  if (count <= fit) return count;
  const rows = Math.ceil(count / fit);
  return Math.ceil(count / rows);
}

// useBalancedGrid sizes a tile grid's columns from its own width.
export function useBalancedGrid(
  el: Ref<HTMLElement | null>,
  count: MaybeRefOrGetter<number>,
  minWidth = 160,
  gap = 12,
) {
  const { width } = useElementSize(el);
  return computed(() => {
    // Before the first measure, fall back to the CSS auto-fit columns.
    if (!width.value) return undefined;
    const cols = balancedColumns(toValue(count), width.value, minWidth, gap);
    return { gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` };
  });
}
