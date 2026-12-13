import { computed, ref, watch, type Ref } from "vue";
import { useElementSize } from "@vueuse/core";

// The bar's unfolded width is remembered, so the room the title would have
// with labels shown stays measurable while folded; folding therefore never
// flips back just because it freed the space it was meant to free.
export function foldingState(
  titleWidth: Ref<number>,
  barWidth: Ref<number>,
  minTitle: number,
) {
  const fullBar = ref(0);
  const folded = computed(
    () =>
      fullBar.value > 0 &&
      titleWidth.value + barWidth.value - fullBar.value < minTitle,
  );
  watch(
    barWidth,
    (w) => {
      if (!folded.value && w > 0) fullBar.value = w;
    },
    { immediate: true },
  );
  return {
    folded,
    // Unfolded, the bar shows its full content, so its current width is the
    // new full width; folded, unfold first so the next resize measures it.
    remeasure: () => {
      fullBar.value = folded.value ? 0 : barWidth.value;
    },
  };
}

// Folds a header bar (labelled actions → icons) when keeping its labels
// would squeeze the title below minTitle pixels.
export function useFoldingBar(
  title: Ref<HTMLElement | null>,
  bar: Ref<HTMLElement | null>,
  minTitle = 240,
) {
  const box = { box: "border-box" } as const;
  const { width: titleWidth } = useElementSize(title, undefined, box);
  const { width: barWidth } = useElementSize(bar, undefined, box);
  return foldingState(titleWidth, barWidth, minTitle);
}
