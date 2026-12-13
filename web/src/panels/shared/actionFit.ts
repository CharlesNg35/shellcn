import { computed, nextTick, onMounted, ref, watch, type Ref } from "vue";
import { useResizeObserver } from "@vueuse/core";

const GAP_PX = 8;
const MORE_GUESS_PX = 52;

// How many of the leading units fit in `room` pixels, keeping space for the
// overflow button whenever some are left out.
export function fitCount(
  widths: number[],
  room: number,
  moreWidth = MORE_GUESS_PX,
  gap = GAP_PX,
): number {
  const total = widths.reduce((sum, w, i) => sum + w + (i ? gap : 0), 0);
  if (total <= room) return widths.length;
  let used = moreWidth;
  let count = 0;
  for (const w of widths) {
    if (used + gap + w > room) break;
    used += gap + w;
    count++;
  }
  return count;
}

// Keeps an action bar on one row inside the room its host gives it: every
// unit is measured once as drawn, the bar asks for its full width as its flex
// basis, and what does not fit goes to the overflow menu. Folding therefore
// never changes the room it is judged against, so it cannot oscillate.
export function useActionFit(
  root: Ref<HTMLElement | null>,
  keys: Ref<string[]>,
  enabled: () => boolean,
  hasMore: () => boolean,
) {
  const widths = ref(new Map<string, number>());
  const moreWidth = ref(MORE_GUESS_PX);
  const room = ref(Number.POSITIVE_INFINITY);

  function measure(): void {
    const el = root.value;
    if (!el || !enabled()) return;
    for (const unit of el.querySelectorAll<HTMLElement>("[data-fit-key]")) {
      const w = unit.getBoundingClientRect().width;
      if (w > 0) widths.value.set(unit.dataset.fitKey!, w);
    }
    const more = el.querySelector<HTMLElement>("[data-fit-more]");
    if (more?.offsetWidth) moreWidth.value = more.offsetWidth;
    room.value = el.clientWidth;
  }

  onMounted(measure);
  useResizeObserver(root, measure);
  // Keyed by content: the host recomputes the array on every record change.
  watch(
    () => keys.value.join("\n"),
    () => {
      room.value = Number.POSITIVE_INFINITY;
      void nextTick(measure);
    },
  );

  const known = computed(() =>
    keys.value.every((key) => widths.value.has(key)),
  );
  const fullWidth = computed(() => {
    if (!known.value) return null;
    const units = keys.value.reduce(
      (sum, key, i) => sum + widths.value.get(key)! + (i ? GAP_PX : 0),
      0,
    );
    return hasMore() ? units + GAP_PX + moreWidth.value : units;
  });
  const count = computed(() => {
    if (!enabled() || !known.value) return keys.value.length;
    const unitWidths = keys.value.map((key) => widths.value.get(key)!);
    return hasMore()
      ? fitCount(unitWidths, room.value - moreWidth.value - GAP_PX, 0)
      : fitCount(unitWidths, room.value, moreWidth.value);
  });
  const style = computed(() =>
    enabled() && fullWidth.value != null
      ? { flex: `0 1 ${Math.ceil(fullWidth.value) + 1}px`, minWidth: "0" }
      : undefined,
  );
  return { count, style, measure };
}
