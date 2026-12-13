import { computed } from "vue";
import { usePreferencesState, type Density } from "@/stores/preferences";

export type TableDensity = Density;

// Row heights per density; the virtual scroller needs them exact.
export const ROW_HEIGHT: Record<TableDensity, number> = {
  comfortable: 37,
  compact: 27,
};

// The grid reads density, page size and time zone from the user's
// preferences; the grid's own density toggle writes the same preference.
export function useTablePreferences() {
  const state = usePreferencesState();
  const density = computed<TableDensity>({
    get: () => state.values.value.density,
    set: (d) => state.update({ density: d }),
  });
  return {
    density,
    defaultPageSize: computed(() => state.values.value.defaultPageSize),
    timeZone: computed(() => state.values.value.timeZone),
    toggleDensity: () => {
      density.value = density.value === "compact" ? "comfortable" : "compact";
    },
  };
}
