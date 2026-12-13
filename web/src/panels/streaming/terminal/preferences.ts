import { computed } from "vue";
import { createGlobalState, useLocalStorage } from "@vueuse/core";

export const MIN_FONT_SIZE = 8;
export const MAX_FONT_SIZE = 28;
export const DEFAULT_FONT_SIZE = 14;

export const CURSOR_STYLES = ["block", "bar", "underline"] as const;
export type CursorStyle = (typeof CURSOR_STYLES)[number];

export const SCROLLBACK_CHOICES = [1_000, 10_000, 50_000, 100_000] as const;

// xterm stores each buffer cell as three 32-bit words.
const BYTES_PER_CELL = 12;

export function scrollbackMemoryHint(lines: number, columns: number): string {
  const mb = Math.max(
    1,
    Math.round((lines * columns * BYTES_PER_CELL) / 2 ** 20),
  );
  return `About ${mb} MB per terminal at ${columns} columns; every split pane keeps its own.`;
}

export interface TerminalPreferences {
  fontSize: number;
  // Empty means the built-in monospace stack; a custom family is put first and
  // the stack stays as the fallback.
  fontFamily: string;
  copyOnSelect: boolean;
  // Off by default: xterm's screen-reader mode drops text inserted without a
  // key press (emoji pickers, mobile keyboards, dictation) and re-sends IME
  // compositions, so only users who need it should opt in.
  screenReaderMode: boolean;
  cursorStyle: CursorStyle;
  cursorBlink: boolean;
  scrollback: number;
  // Off by default: it types a hook into every new shell so a file pane can
  // follow the shell's folder.
  shellIntegration: boolean;
}

export type TerminalToggle =
  "copyOnSelect" | "screenReaderMode" | "cursorBlink" | "shellIntegration";

export interface TerminalDisplay {
  cursorStyle: CursorStyle;
  cursorBlink: boolean;
  scrollback: number;
}

const MAX_FONT_FAMILY_LENGTH = 200;

const defaults: TerminalPreferences = {
  fontSize: DEFAULT_FONT_SIZE,
  fontFamily: "",
  copyOnSelect: false,
  screenReaderMode: false,
  cursorStyle: "block",
  cursorBlink: true,
  scrollback: 10_000,
  shellIntegration: false,
};

function clampFont(size: number): number {
  if (!Number.isFinite(size)) return DEFAULT_FONT_SIZE;
  return Math.max(MIN_FONT_SIZE, Math.min(MAX_FONT_SIZE, Math.round(size)));
}

// Values come from localStorage, so anything outside the offered choices falls
// back to the default.
function sanitize(prefs: TerminalPreferences): TerminalPreferences {
  return {
    ...prefs,
    fontSize: clampFont(prefs.fontSize),
    fontFamily:
      typeof prefs.fontFamily === "string"
        ? prefs.fontFamily.trim().slice(0, MAX_FONT_FAMILY_LENGTH)
        : defaults.fontFamily,
    cursorStyle: CURSOR_STYLES.includes(prefs.cursorStyle)
      ? prefs.cursorStyle
      : defaults.cursorStyle,
    scrollback: (SCROLLBACK_CHOICES as readonly number[]).includes(
      prefs.scrollback,
    )
      ? prefs.scrollback
      : defaults.scrollback,
  };
}

// One preference set shared by every terminal (and persisted per browser), so a
// zoom or a toggle applies to all panes and survives remounts.
export const useTerminalPreferences = createGlobalState(() => {
  const stored = useLocalStorage<TerminalPreferences>(
    "shellcn.terminal.preferences",
    { ...defaults },
    { mergeDefaults: true },
  );
  const preferences = computed(() => sanitize(stored.value));

  function update(patch: Partial<TerminalPreferences>): void {
    stored.value = sanitize({ ...preferences.value, ...patch });
  }

  const fontSize = computed({
    get: () => preferences.value.fontSize,
    set: (size: number) => update({ fontSize: size }),
  });

  const display = computed<TerminalDisplay>(() => ({
    cursorStyle: preferences.value.cursorStyle,
    cursorBlink: preferences.value.cursorBlink,
    scrollback: preferences.value.scrollback,
  }));

  const fontFamily = computed(() => preferences.value.fontFamily);

  return {
    defaults,
    preferences,
    fontSize,
    fontFamily,
    display,
    update,
    toggle: (key: TerminalToggle) => update({ [key]: !preferences.value[key] }),
    zoomBy: (delta: number) => {
      fontSize.value = fontSize.value + delta;
    },
    resetZoom: () => {
      fontSize.value = DEFAULT_FONT_SIZE;
    },
    reset: () => {
      stored.value = { ...defaults };
    },
  };
});
