import { ref } from "vue";
import { createGlobalState } from "@vueuse/core";

export const usePaletteState = createGlobalState(() => ({
  paletteOpen: ref(false),
  shortcutsOpen: ref(false),
}));
