import { computed, onBeforeUnmount, shallowReactive, type Ref } from "vue";
import {
  useElementBounding,
  useWindowSize,
  type MaybeComputedElementRef,
} from "@vueuse/core";

interface Region {
  top: Ref<number>;
  left: Ref<number>;
  right: Ref<number>;
  height: Ref<number>;
}

const regions = shallowReactive(new Set<Region>());

// useToastClearance marks an element toasts must never cover, such as a tray
// docked to the bottom of a panel whose buttons stay clickable while a toast
// is up (a hovered toast pauses and would otherwise sit over them).
export function useToastClearance(target: MaybeComputedElementRef): void {
  const { top, left, right, height } = useElementBounding(target);
  const region: Region = { top, left, right, height };
  regions.add(region);
  onBeforeUnmount(() => regions.delete(region));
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
