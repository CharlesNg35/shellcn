import { computed } from "vue";
import { createGlobalState, useLocalStorage } from "@vueuse/core";

export type TableDensity = "comfortable" | "compact";

// Row heights per density; the virtual scroller needs them exact.
export const ROW_HEIGHT: Record<TableDensity, number> = {
  comfortable: 37,
  compact: 27,
};

// One density for every grid, persisted per browser like the terminal's
// preferences, so switching it once applies everywhere.
export const useTablePreferences = createGlobalState(() => {
  const stored = useLocalStorage<{ density: TableDensity }>(
    "shellcn.table.preferences",
    { density: "comfortable" },
    { mergeDefaults: true },
  );
  const density = computed<TableDensity>({
    get: () => (stored.value.density === "compact" ? "compact" : "comfortable"),
    set: (d) => {
      stored.value = { ...stored.value, density: d };
    },
  });
  return {
    density,
    toggleDensity: () => {
      density.value = density.value === "compact" ? "comfortable" : "compact";
    },
  };
});
