import { computed, watchEffect, type WritableComputedRef } from "vue";
import { defineStore } from "pinia";
import { createGlobalState, useLocalStorage } from "@vueuse/core";
import { useTheme, type ThemeMode } from "../composables/useTheme";
import { useTerminalPreferences } from "../panels/streaming/terminal/preferences";

export const DENSITIES = ["comfortable", "compact"] as const;
export type Density = (typeof DENSITIES)[number];

export const PAGE_SIZES = [25, 50, 100, 250, 500, 1000] as const;
export type PageSize = (typeof PAGE_SIZES)[number];

export const DATE_FORMATS = ["locale", "iso", "relative"] as const;
export type DateFormat = (typeof DATE_FORMATS)[number];

export const EDITOR_KEYMAPS = ["default", "vim", "emacs"] as const;
export type EditorKeymap = (typeof EDITOR_KEYMAPS)[number];

export const LOCAL_TIME_ZONE = "local";
export const UTC_TIME_ZONE = "utc";

export interface StoredPreferences {
  density: Density;
  defaultPageSize: PageSize;
  dateFormat: DateFormat;
  timeZone: string;
  editorKeymap: EditorKeymap;
  // Below 1280px the app sidebar folds to a rail unless the user pins it open.
  sidebarPinned: boolean;
}

export const DEFAULT_PREFERENCES: StoredPreferences = {
  density: "comfortable",
  defaultPageSize: 50,
  dateFormat: "locale",
  timeZone: LOCAL_TIME_ZONE,
  editorKeymap: "default",
  sidebarPinned: false,
};

const STORAGE_KEY = "shellcn.preferences";

function oneOf<T>(choices: readonly T[], value: unknown, fallback: T): T {
  return choices.includes(value as T) ? (value as T) : fallback;
}

export function isValidTimeZone(zone: unknown): zone is string {
  if (typeof zone !== "string" || !zone) return false;
  if (zone === LOCAL_TIME_ZONE || zone === UTC_TIME_ZONE) return true;
  try {
    new Intl.DateTimeFormat(undefined, { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}

// Stored values come from localStorage, so anything outside the offered
// choices falls back to its default.
export function sanitizePreferences(
  raw: Partial<StoredPreferences> | null | undefined,
): StoredPreferences {
  const d = DEFAULT_PREFERENCES;
  const value = raw ?? {};
  return {
    density: oneOf(DENSITIES, value.density, d.density),
    defaultPageSize: oneOf(
      PAGE_SIZES,
      Number(value.defaultPageSize),
      d.defaultPageSize,
    ),
    dateFormat: oneOf(DATE_FORMATS, value.dateFormat, d.dateFormat),
    timeZone: isValidTimeZone(value.timeZone) ? value.timeZone : d.timeZone,
    editorKeymap: oneOf(EDITOR_KEYMAPS, value.editorKeymap, d.editorKeymap),
    sidebarPinned: value.sidebarPinned === true,
  };
}

// The grid kept its own density under this key before it read the
// preferences; a value chosen there carries over once.
const LEGACY_TABLE_KEY = "shellcn.table.preferences";

function migrateLegacyDensity(): void {
  if (typeof localStorage === "undefined") return;
  const legacy = localStorage.getItem(LEGACY_TABLE_KEY);
  if (legacy === null) return;
  localStorage.removeItem(LEGACY_TABLE_KEY);
  if (localStorage.getItem(STORAGE_KEY) !== null) return;
  try {
    const density = (JSON.parse(legacy) as { density?: unknown }).density;
    if (density === "compact") {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({ ...DEFAULT_PREFERENCES, density }),
      );
    }
  } catch {
    // An unreadable legacy value is simply dropped.
  }
}

// The persisted preference set, usable outside components (grid cell
// formatters, the editor keymap) and shared by the Pinia store.
export const usePreferencesState = createGlobalState(() => {
  migrateLegacyDensity();
  const stored = useLocalStorage<StoredPreferences>(
    STORAGE_KEY,
    { ...DEFAULT_PREFERENCES },
    { mergeDefaults: true },
  );
  const values = computed(() => sanitizePreferences(stored.value));

  function update(patch: Partial<StoredPreferences>): void {
    stored.value = sanitizePreferences({ ...values.value, ...patch });
  }

  return {
    values,
    update,
    reset: () => {
      stored.value = { ...DEFAULT_PREFERENCES };
    },
  };
});

export function useDefaultPageSize() {
  const state = usePreferencesState();
  return computed(() => state.values.value.defaultPageSize);
}

// Every grid reads its cell padding from variables keyed off data-density, so
// the preference reaches tables the app renders with PrimeVue's DataTable too.
export const useDensityAttribute = createGlobalState(() => {
  const state = usePreferencesState();
  watchEffect(
    () => {
      if (typeof document === "undefined") return;
      document.documentElement.dataset.density = state.values.value.density;
    },
    { flush: "sync" },
  );
});

function field<K extends keyof StoredPreferences>(
  state: ReturnType<typeof usePreferencesState>,
  key: K,
): WritableComputedRef<StoredPreferences[K]> {
  return computed({
    get: () => state.values.value[key],
    set: (value) => state.update({ [key]: value }),
  });
}

// One place for every per-browser preference. Theme and terminal font are
// proxied onto their existing owners so there is a single source of truth.
export const usePreferencesStore = defineStore("preferences", () => {
  const state = usePreferencesState();
  const theme = useTheme();
  const terminal = useTerminalPreferences();

  const themeMode = computed<ThemeMode>({
    get: () => theme.mode.value,
    set: (mode) => theme.set(mode),
  });
  const terminalFontSize = computed({
    get: () => terminal.fontSize.value,
    set: (size: number) => {
      terminal.fontSize.value = size;
    },
  });
  const terminalFontFamily = computed({
    get: () => terminal.preferences.value.fontFamily,
    set: (fontFamily: string) => terminal.update({ fontFamily }),
  });

  function reset(): void {
    state.reset();
    theme.set("system");
    terminal.update({
      fontSize: terminal.defaults.fontSize,
      fontFamily: terminal.defaults.fontFamily,
    });
  }

  return {
    density: field(state, "density"),
    defaultPageSize: field(state, "defaultPageSize"),
    dateFormat: field(state, "dateFormat"),
    timeZone: field(state, "timeZone"),
    editorKeymap: field(state, "editorKeymap"),
    theme: themeMode,
    terminalFontSize,
    terminalFontFamily,
    reset,
  };
});
