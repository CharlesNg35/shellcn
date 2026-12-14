import {
  computed,
  onBeforeUnmount,
  readonly,
  ref,
  shallowRef,
  watch,
  type Ref,
} from "vue";
import {
  unrefElement,
  useElementBounding,
  useMutationObserver,
  useResizeObserver,
  type MaybeComputedElementRef,
} from "@vueuse/core";

// Shared panel parts docked to a panel's bottom edge (pagers, status bars,
// footers) carry this attribute, so the shell can measure them without
// knowing which panel is open.
export const BOTTOM_DOCK_ATTR = "data-bottom-dock";

const DOCK = `[${BOTTOM_DOCK_ATTR}]`;

function holdsDock(node: Node): boolean {
  return (
    node instanceof Element &&
    (node.matches(DOCK) || !!node.querySelector(DOCK))
  );
}

function touchesDock(r: MutationRecord): boolean {
  return (
    Array.prototype.some.call(r.addedNodes, holdsDock) ||
    Array.prototype.some.call(r.removedNodes, holdsDock)
  );
}

// useDockedBand returns the height, from target's bottom edge, of the tallest
// visible bottom-docked controls inside it, and never less than fallback. A
// dock counts when its bottom sits within fallback pixels of target's bottom or
// of a counted dock's top, so a pager above an open dock or a bit of padding
// still registers.
export function useDockedBand(
  target: MaybeComputedElementRef,
  fallback: number,
): Readonly<Ref<number>> {
  const band = ref(fallback);
  const docks = shallowRef<HTMLElement[]>([]);
  // The shell never scrolls, so the target moves only on resize; listening to
  // every scroll would force a layout per scroll event inside a grid.
  const { bottom } = useElementBounding(target, { windowScroll: false });

  function measure(): void {
    const root = unrefElement(target);
    if (!root) {
      band.value = fallback;
      return;
    }
    const edge = root.getBoundingClientRect().bottom;
    const rects = docks.value
      .map((d) => d.getBoundingClientRect())
      .filter((r) => r.height);
    // Docks stack: a pager resting on an open bottom dock counts as well.
    let top = edge;
    for (let changed = true; changed;) {
      changed = false;
      for (const r of rects) {
        if (r.top < top && r.bottom >= top - fallback) {
          top = r.top;
          changed = true;
        }
      }
    }
    band.value = Math.max(fallback, Math.ceil(edge - top));
  }

  function collect(): void {
    const root = unrefElement(target);
    docks.value = root
      ? Array.from(root.querySelectorAll<HTMLElement>(`[${BOTTOM_DOCK_ATTR}]`))
      : [];
    measure();
  }

  // A busy panel (terminal, grid) mutates constantly; rescan only when a dock
  // comes or goes, at most once a frame.
  let frame = 0;
  function scheduleCollect(): void {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      collect();
    });
  }
  onBeforeUnmount(() => cancelAnimationFrame(frame));

  useMutationObserver(
    target,
    (records) => {
      if (records.some(touchesDock)) scheduleCollect();
    },
    {
      childList: true,
      subtree: true,
    },
  );
  // A dock can move without resizing: when a strip below it collapses, some
  // box between it and the root grows and the dock slides down. Watching that
  // chain catches the move without measuring on scroll.
  const observed = computed(() => {
    const root = unrefElement(target);
    const els = new Set<HTMLElement>();
    for (const dock of docks.value)
      for (
        let el: HTMLElement | null = dock;
        el && el !== root && !els.has(el);
        el = el.parentElement
      )
        els.add(el);
    return [...els];
  });
  useResizeObserver(observed, measure);
  watch(bottom, measure);
  watch(() => unrefElement(target), collect, {
    immediate: true,
    flush: "post",
  });

  return readonly(band);
}
