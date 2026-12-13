import {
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

// useDockedBand returns the height, from target's bottom edge, of the tallest
// visible bottom-docked control inside it, and never less than fallback. A dock
// counts when its bottom sits within fallback pixels of target's bottom, so a
// footer above a tray or a bit of padding still registers.
export function useDockedBand(
  target: MaybeComputedElementRef,
  fallback: number,
): Readonly<Ref<number>> {
  const band = ref(fallback);
  const docks = shallowRef<HTMLElement[]>([]);
  const { bottom } = useElementBounding(target);

  function measure(): void {
    const root = unrefElement(target);
    if (!root) {
      band.value = fallback;
      return;
    }
    const edge = root.getBoundingClientRect().bottom;
    let tallest = fallback;
    for (const dock of docks.value) {
      const r = dock.getBoundingClientRect();
      if (!r.height || r.bottom < edge - fallback) continue;
      tallest = Math.max(tallest, Math.ceil(edge - r.top));
    }
    band.value = tallest;
  }

  function collect(): void {
    const root = unrefElement(target);
    docks.value = root
      ? Array.from(root.querySelectorAll<HTMLElement>(`[${BOTTOM_DOCK_ATTR}]`))
      : [];
    measure();
  }

  // A busy panel (terminal, grid) mutates constantly; rescan at most once a frame.
  let frame = 0;
  function scheduleCollect(): void {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      collect();
    });
  }
  onBeforeUnmount(() => cancelAnimationFrame(frame));

  useMutationObserver(target, scheduleCollect, {
    childList: true,
    subtree: true,
  });
  useResizeObserver(docks, measure);
  watch(bottom, measure);
  watch(() => unrefElement(target), collect, {
    immediate: true,
    flush: "post",
  });

  return readonly(band);
}
