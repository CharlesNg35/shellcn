import { computed, ref, watch, type Ref } from "vue";
import { useUserStorage } from "@/composables/useUserStorage";
import { useAuthStore } from "@/stores/auth";
import type { QualityPreset, ScaleMode } from "./types";

const SCALE_MODES: ScaleMode[] = ["fit", "actual", "remote"];
const QUALITY_PRESETS: QualityPreset[] = ["high", "balanced", "low"];

interface DisplayChoice {
  scale?: ScaleMode;
  quality?: QualityPreset;
}

interface DisplayPreferences {
  last: DisplayChoice;
  connections: Record<string, DisplayChoice>;
}

// Browser-wide choices from before they were kept per user and connection.
const ORPHANED_KEYS = ["shellcn.desktop.scale", "shellcn.desktop.quality"];

function forgetOrphanedKeys(): void {
  try {
    for (const key of ORPHANED_KEYS) localStorage.removeItem(key);
  } catch {
    // Storage disabled: nothing to forget.
  }
}

// Scaling and quality are remembered per connection, like a saved client
// profile: a slow site keeps "low" while a LAN host stays sharp. The last
// choice anywhere is the default for connections without their own. Both
// belong to the signed-in user. View-only is per session because it guards
// one specific desktop.
export function useDesktopPreferences(
  canResize: Ref<boolean>,
  connectionId: () => string,
) {
  forgetOrphanedKeys();
  const stored = useUserStorage<DisplayPreferences>("desktop.display", {
    last: {},
    connections: {},
  });
  const viewOnly = ref(false);
  // The last choice is read once, so an open desktop never rescales because
  // another one changed.
  const opened = ref<DisplayChoice>({ ...stored.value.last });
  watch(
    () => useAuthStore().user?.id,
    () => (opened.value = { ...stored.value.last }),
    { flush: "sync" },
  );

  const own = () => stored.value.connections?.[connectionId()] ?? {};
  const remember = (change: DisplayChoice) => {
    const id = connectionId();
    const connections = stored.value.connections ?? {};
    stored.value = {
      last: { ...stored.value.last, ...change },
      connections: { ...connections, [id]: { ...connections[id], ...change } },
    };
  };

  const scaleMode = computed<ScaleMode>({
    get() {
      const choice = own().scale ?? opened.value.scale ?? "fit";
      const mode = SCALE_MODES.includes(choice) ? choice : "fit";
      return mode === "remote" && !canResize.value ? "fit" : mode;
    },
    set(mode) {
      remember({ scale: mode });
    },
  });

  const quality = computed<QualityPreset>({
    get() {
      const choice = own().quality ?? opened.value.quality ?? "balanced";
      return QUALITY_PRESETS.includes(choice) ? choice : "balanced";
    },
    set(preset) {
      remember({ quality: preset });
    },
  });

  return { scaleMode, quality, viewOnly };
}
