import { computed, onScopeDispose, ref, watch, type Ref } from "vue";
import { useVirtualizer } from "@tanstack/vue-virtual";

export interface VirtualRowsOptions {
  scroller: () => HTMLElement | null | undefined;
  count: Ref<number>;
  rowHeight: Ref<number>;
  enabled: Ref<boolean>;
  overscan?: number;
}

export const FIRST_PAINT_ROWS = 25;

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
      // Observing the scroller reads its rect at once, a forced layout in the
      // middle of the grid's mount; an unwindowed page needs no observer.
      getScrollElement: () => (o.enabled.value ? (o.scroller() ?? null) : null),
      estimateSize: () => o.rowHeight.value,
      overscan: o.overscan ?? 10,
    })),
  );

  // When an unwindowed page first fills, a screenful of rows mounts in the
  // first task and the rest a frame later, so opening a table is two short
  // tasks instead of one long one. Refreshes and page changes patch in place.
  const shown = ref(Infinity);
  let frame = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function stopStagger(): void {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
  }
  watch(
    () => o.count.value,
    (n, prev) => {
      if (o.enabled.value || prev || n <= FIRST_PAINT_ROWS) return;
      stopStagger();
      shown.value = FIRST_PAINT_ROWS;
      frame = requestAnimationFrame(() => {
        timer = setTimeout(() => {
          shown.value = Infinity;
        });
      });
    },
    { flush: "sync", immediate: true },
  );
  onScopeDispose(stopStagger);

  const visible = computed<VisibleRow[]>(() => {
    if (!o.enabled.value)
      return Array.from(
        { length: Math.min(o.count.value, shown.value) },
        (_, index) => ({ index }),
      );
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
