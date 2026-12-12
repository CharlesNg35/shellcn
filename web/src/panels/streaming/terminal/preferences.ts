import { computed } from "vue";
import { createGlobalState, useLocalStorage } from "@vueuse/core";

export const MIN_FONT_SIZE = 8;
export const MAX_FONT_SIZE = 28;
export const DEFAULT_FONT_SIZE = 14;

export interface TerminalPreferences {
  fontSize: number;
  copyOnSelect: boolean;
  // Off by default: xterm's screen-reader mode drops text inserted without a
  // key press (emoji pickers, mobile keyboards, dictation) and re-sends IME
  // compositions, so only users who need it should opt in.
  screenReaderMode: boolean;
}

const defaults: TerminalPreferences = {
  fontSize: DEFAULT_FONT_SIZE,
  copyOnSelect: false,
  screenReaderMode: false,
};

function clampFont(size: number): number {
  if (!Number.isFinite(size)) return DEFAULT_FONT_SIZE;
  return Math.max(MIN_FONT_SIZE, Math.min(MAX_FONT_SIZE, Math.round(size)));
}

// One preference set shared by every terminal (and persisted per browser), so a
// zoom or a toggle applies to all panes and survives remounts.
export const useTerminalPreferences = createGlobalState(() => {
  const stored = useLocalStorage<TerminalPreferences>(
    "shellcn.terminal.preferences",
    { ...defaults },
    { mergeDefaults: true },
  );

  const fontSize = computed({
    get: () => clampFont(stored.value.fontSize),
    set: (size: number) => {
      stored.value = { ...stored.value, fontSize: clampFont(size) };
    },
  });

  function toggle(key: "copyOnSelect" | "screenReaderMode"): void {
    stored.value = { ...stored.value, [key]: !stored.value[key] };
  }

  return {
    preferences: stored,
    fontSize,
    zoomBy: (delta: number) => {
      fontSize.value = fontSize.value + delta;
    },
    resetZoom: () => {
      fontSize.value = DEFAULT_FONT_SIZE;
    },
    toggle,
  };
});
