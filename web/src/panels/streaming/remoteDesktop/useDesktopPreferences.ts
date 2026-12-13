import { computed, ref, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { QualityPreset, ScaleMode } from "./types";

const SCALE_MODES: ScaleMode[] = ["fit", "actual", "remote"];
const QUALITY_PRESETS: QualityPreset[] = ["high", "balanced", "low"];

interface ConnectionDisplay {
  scale?: ScaleMode;
  quality?: QualityPreset;
}

// Scaling and quality are remembered per connection, like a saved client
// profile: a slow site keeps "low" while a LAN host stays sharp. The last
// choice anywhere is the default for connections without their own.
// View-only is per session because it guards one specific desktop.
export function useDesktopPreferences(
  canResize: Ref<boolean>,
  connectionId: () => string,
) {
  const lastScale = useLocalStorage<ScaleMode>("shellcn.desktop.scale", "fit");
  const lastQuality = useLocalStorage<QualityPreset>(
    "shellcn.desktop.quality",
    "balanced",
  );
  const perConnection = useLocalStorage<Record<string, ConnectionDisplay>>(
    "shellcn.desktop.display",
    {},
  );
  const viewOnly = ref(false);

  const own = () => perConnection.value[connectionId()] ?? {};
  const remember = (change: ConnectionDisplay) => {
    const id = connectionId();
    perConnection.value = {
      ...perConnection.value,
      [id]: { ...perConnection.value[id], ...change },
    };
  };

  const scaleMode = computed<ScaleMode>({
    get() {
      const stored = own().scale ?? lastScale.value;
      const mode = SCALE_MODES.includes(stored) ? stored : "fit";
      return mode === "remote" && !canResize.value ? "fit" : mode;
    },
    set(mode) {
      lastScale.value = mode;
      remember({ scale: mode });
    },
  });

  const quality = computed<QualityPreset>({
    get() {
      const stored = own().quality ?? lastQuality.value;
      return QUALITY_PRESETS.includes(stored) ? stored : "balanced";
    },
    set(preset) {
      lastQuality.value = preset;
      remember({ quality: preset });
    },
  });

  return { scaleMode, quality, viewOnly };
}
