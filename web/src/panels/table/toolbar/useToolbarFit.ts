import { computed, ref, type Ref } from "vue";
import { useResizeObserver } from "@vueuse/core";

// How the table toolbar's secondary controls (columns, density, export,
// refresh) are shown so the toolbar stays one row: labelled, as icons with
// tooltips, or folded into one "more" menu. The filter flexes into what is
// left; primary actions keep their labels until even the menu does not fit.
export type ToolbarTier = "full" | "icons" | "more";

const PADDING_PX = 32;
const GAP_PX = 12;
export const FILTER_MIN_PX = 144;
const TOTAL_PX = 64;
// Starting guesses for the secondary group's width in each tier; each is
// replaced by the real width once the group has been drawn in that tier, so
// zoom, fonts and absent controls are judged as they are.
export const SECONDARY_GUESS_PX: Record<ToolbarTier, number> = {
  full: 340,
  icons: 176,
  more: 36,
};

export interface ToolbarFitOptions {
  toolbar: Ref<HTMLElement | null | undefined>;
  primary: Ref<HTMLElement | null | undefined>;
  // Secondary controls present at all; without them only the primary group
  // competes with the filter.
  hasSecondary: Ref<boolean>;
  secondary: Ref<HTMLElement | null | undefined>;
}

export function toolbarTier(
  width: number,
  primary: number,
  hasSecondary: boolean,
  secondary: Record<ToolbarTier, number> = SECONDARY_GUESS_PX,
): { tier: ToolbarTier; showTotal: boolean; foldPrimary: boolean } {
  if (width <= 0) return { tier: "full", showTotal: true, foldPrimary: false };
  const room =
    width - PADDING_PX - FILTER_MIN_PX - (primary ? primary + GAP_PX : 0);
  const fits = (t: ToolbarTier) =>
    !hasSecondary || room >= secondary[t] + GAP_PX;
  if (fits("full") && room >= secondary.full + TOTAL_PX + 2 * GAP_PX)
    return { tier: "full", showTotal: true, foldPrimary: false };
  if (fits("full"))
    return { tier: "full", showTotal: false, foldPrimary: false };
  if (fits("icons"))
    return { tier: "icons", showTotal: false, foldPrimary: false };
  return { tier: "more", showTotal: false, foldPrimary: !fits("more") };
}

export function useToolbarFit(o: ToolbarFitOptions) {
  const width = ref(0);
  // The primary group's labelled width, kept while it is folded so folding
  // does not flip back and forth.
  const primaryWidth = ref(0);
  const secondaryWidths = ref({ ...SECONDARY_GUESS_PX });
  const fit = computed(() =>
    toolbarTier(
      width.value,
      primaryWidth.value,
      o.hasSecondary.value,
      secondaryWidths.value,
    ),
  );

  useResizeObserver(o.toolbar, (entries) => {
    width.value = entries[0]?.contentRect.width
      ? (entries[0].target as HTMLElement).clientWidth
      : 0;
  });
  useResizeObserver(o.primary, (entries) => {
    if (fit.value.foldPrimary) return;
    primaryWidth.value =
      (entries[0]?.target as HTMLElement | undefined)?.offsetWidth ?? 0;
  });

  useResizeObserver(o.secondary, (entries) => {
    const px = (entries[0]?.target as HTMLElement | undefined)?.offsetWidth;
    const tier = fit.value.tier;
    if (px && px !== secondaryWidths.value[tier]) {
      secondaryWidths.value = { ...secondaryWidths.value, [tier]: px };
    }
  });

  return {
    tier: computed(() => fit.value.tier),
    showTotal: computed(() => fit.value.showTotal),
    foldPrimary: computed(() => fit.value.foldPrimary),
  };
}
