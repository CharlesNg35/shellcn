import {
  computed,
  onBeforeUnmount,
  shallowReactive,
  toValue,
  type MaybeRefOrGetter,
  type Ref,
} from "vue";
import {
  useElementBounding,
  useWindowSize,
  type MaybeComputedElementRef,
} from "@vueuse/core";

interface Region {
  top: Readonly<Ref<number>>;
  right: Readonly<Ref<number>>;
  height: Readonly<Ref<number>>;
}

export interface ToastClearanceOptions {
  // Clear only this many pixels up from the element's bottom edge, e.g. the
  // footer row of a content area, instead of the whole element.
  band?: MaybeRefOrGetter<number | undefined>;
}

const regions = shallowReactive(new Set<Region>());

// useToastClearance marks an element toasts must never cover, such as a tray
// docked to the bottom of a panel whose buttons stay clickable while a toast
// is up (a hovered toast pauses and would otherwise sit over them).
export function useToastClearance(
  target: MaybeComputedElementRef,
  options: ToastClearanceOptions = {},
): void {
  // Scrolls inside the shell never move the target; a scroll listener would
  // force a layout per scroll event.
  const { top, bottom, right, height } = useElementBounding(target, {
    windowScroll: false,
  });
  const band = options.band;
  const region: Region =
    band === undefined
      ? { top, right, height }
      : {
          top: computed(
            () => bottom.value - clamp(toValue(band), height.value),
          ),
          right,
          height: computed(() => clamp(toValue(band), height.value)),
        };
  regions.add(region);
  onBeforeUnmount(() => regions.delete(region));
}

function clamp(band: number | undefined, height: number): number {
  return band ? Math.min(band, height) : height;
}

// useToastLift returns how far a bottom-right toaster of the given width
// (gutter included) must rise to clear every registered element beneath it.
export function useToastLift(width: number) {
  const viewport = useWindowSize();
  return computed(() => {
    const columnLeft = viewport.width.value - width;
    let lift = 0;
    for (const r of regions) {
      if (!r.height.value || r.right.value <= columnLeft) continue;
      lift = Math.max(lift, viewport.height.value - r.top.value);
    }
    // Keep the toaster on screen even beside a very tall region.
    return Math.min(Math.max(0, lift), viewport.height.value * 0.6);
  });
}
