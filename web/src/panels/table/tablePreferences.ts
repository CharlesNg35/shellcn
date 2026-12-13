import { computed } from "vue";
import {
  useDefaultPageSize,
  usePreferencesState,
  type Density,
} from "@/stores/preferences";
import { useShortViewport } from "@/composables/useShortViewport";

export type TableDensity = Density;

// Row heights per density; the virtual scroller needs them exact.
export const ROW_HEIGHT: Record<TableDensity, number> = {
  comfortable: 37,
  compact: 27,
};

// The grid reads density, page size and time zone from the user's
// preferences; the grid's own density toggle writes the same preference. A
// short viewport always gets compact rows, so the toggle has nothing to do.
export function useTablePreferences() {
  const state = usePreferencesState();
  const short = useShortViewport();
  const density = computed<TableDensity>({
    get: () => (short.value ? "compact" : state.values.value.density),
    set: (d) => state.update({ density: d }),
  });
  return {
    density,
    densityLocked: short,
    defaultPageSize: useDefaultPageSize(),
    timeZone: computed(() => state.values.value.timeZone),
    toggleDensity: () => {
      density.value = density.value === "compact" ? "comfortable" : "compact";
    },
  };
}
