import { computed, ref, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { QualityPreset, ScaleMode } from "./types";

const SCALE_MODES: ScaleMode[] = ["fit", "actual", "remote"];
const QUALITY_PRESETS: QualityPreset[] = ["high", "balanced", "low"];

// Display preferences shared by every remote desktop panel; view-only is per
// session because it guards against accidental input in one specific desktop.
export function useDesktopPreferences(canResize: Ref<boolean>) {
  const storedScale = useLocalStorage<ScaleMode>(
    "shellcn.desktop.scale",
    "fit",
  );
  const storedQuality = useLocalStorage<QualityPreset>(
    "shellcn.desktop.quality",
    "balanced",
  );
  const viewOnly = ref(false);

  const scaleMode = computed<ScaleMode>({
    get() {
      const mode = SCALE_MODES.includes(storedScale.value)
        ? storedScale.value
        : "fit";
      return mode === "remote" && !canResize.value ? "fit" : mode;
    },
    set(mode) {
      storedScale.value = mode;
    },
  });

  const quality = computed<QualityPreset>({
    get() {
      return QUALITY_PRESETS.includes(storedQuality.value)
        ? storedQuality.value
        : "balanced";
    },
    set(preset) {
      storedQuality.value = preset;
    },
  });

  return { scaleMode, quality, viewOnly };
}
