import {
  computed,
  onBeforeUnmount,
  ref,
  shallowReactive,
  toValue,
  watch,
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
export function useToastLift(width: number): Readonly<Ref<number>> {
  const viewport = useWindowSize();
  return computed(() => {
    const columnLeft = viewport.width.value - width;
    let lift = 0;
    for (const r of regions) {
      if (!r.height.value || r.right.value <= columnLeft) continue;
      lift = Math.max(lift, viewport.height.value - r.top.value);
    }
    return Math.max(0, lift);
  });
}

const headers = shallowReactive(new Set<Region>());

// useToastHeadroom marks a header a toaster flipped to the top must sit below.
export function useToastHeadroom(target: MaybeComputedElementRef): void {
  const { bottom, right, height } = useElementBounding(target, {
    windowScroll: false,
  });
  const region: Region = { top: bottom, right, height };
  headers.add(region);
  onBeforeUnmount(() => headers.delete(region));
}

// The gap between a flipped toaster and the header above it, or the viewport.
export const TOASTER_GAP = 16;

function useToasterTop(width: number): Readonly<Ref<number>> {
  const viewport = useWindowSize();
  return computed(() => {
    const columnLeft = viewport.width.value - width;
    let top = 0;
    for (const r of headers) {
      if (!r.height.value || r.right.value <= columnLeft) continue;
      top = Math.max(top, r.top.value);
    }
    return top + TOASTER_GAP;
  });
}

export interface ToastPlacementOptions {
  // While true the toaster keeps its side, so a stack under the pointer or
  // focus never jumps away; it settles once released.
  hold?: MaybeRefOrGetter<boolean>;
}

// useToastPlacement keeps the toaster bottom-right, lifted above docked
// regions, until a stack of the given height no longer fits above them (a
// tall dock and its pager); then it flips to the top-right under the header.
export function useToastPlacement(
  width: number,
  stackHeight: MaybeRefOrGetter<number>,
  edge: number,
  options: ToastPlacementOptions = {},
) {
  const viewport = useWindowSize();
  const raw = useToastLift(width);
  const top = useToasterTop(width);
  const overflows = computed(
    () =>
      edge + raw.value + toValue(stackHeight) >
      viewport.height.value - top.value,
  );
  const flipped = ref(overflows.value);
  watch(
    [overflows, () => toValue(options.hold) ?? false],
    ([over, held]) => {
      if (!held) flipped.value = over;
    },
    { flush: "sync" },
  );
  const lift = computed(() => (flipped.value ? 0 : raw.value));
  return { lift, flipped: computed(() => flipped.value), top };
}
