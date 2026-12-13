import { computed, type Ref } from "vue";
import { useVirtualizer } from "@tanstack/vue-virtual";

export interface VirtualRowsOptions {
  scroller: () => HTMLElement | null | undefined;
  count: Ref<number>;
  rowHeight: Ref<number>;
  enabled: Ref<boolean>;
  overscan?: number;
}

export interface VisibleRow {
  index: number;
}

// useVirtualRows windows a long page into the rows near the viewport, padded
// by spacer heights so the scrollbar spans the whole page. Rows have a fixed
// height per density, so nothing is measured while scrolling.
export function useVirtualRows(o: VirtualRowsOptions) {
  const virtualizer = useVirtualizer(
    computed(() => ({
      count: o.enabled.value ? o.count.value : 0,
      getScrollElement: () => o.scroller() ?? null,
      estimateSize: () => o.rowHeight.value,
      overscan: o.overscan ?? 10,
    })),
  );

  const visible = computed<VisibleRow[]>(() => {
    if (!o.enabled.value)
      return Array.from({ length: o.count.value }, (_, index) => ({ index }));
    return virtualizer.value.getVirtualItems().map((v) => ({ index: v.index }));
  });

  const padTop = computed(() => {
    if (!o.enabled.value) return 0;
    return virtualizer.value.getVirtualItems()[0]?.start ?? 0;
  });

  const padBottom = computed(() => {
    if (!o.enabled.value) return 0;
    const items = virtualizer.value.getVirtualItems();
    const last = items[items.length - 1];
    return Math.max(0, virtualizer.value.getTotalSize() - (last?.end ?? 0));
  });

  // True while the user scrolls a windowed list (until a short pause), so
  // rows can defer costly decorations to when the list is at rest.
  const scrolling = computed(
    () => o.enabled.value && virtualizer.value.isScrolling,
  );

  function scrollToIndex(index: number): void {
    if (o.enabled.value) virtualizer.value.scrollToIndex(index);
  }

  return { visible, padTop, padBottom, scrolling, scrollToIndex };
}
