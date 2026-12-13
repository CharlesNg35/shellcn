import { computed, watchEffect } from "vue";
import {
  createGlobalState,
  useLocalStorage,
  usePreferredDark,
} from "@vueuse/core";

export const THEME_MODES = ["light", "dark", "system"] as const;
export type ThemeMode = (typeof THEME_MODES)[number];
export type Theme = "light" | "dark";

// Kept as a raw string under this key: index.html reads it before first paint.
export const THEME_STORAGE_KEY = "shellcn.theme";

function normalizeMode(value: unknown): ThemeMode {
  return THEME_MODES.includes(value as ThemeMode)
    ? (value as ThemeMode)
    : "system";
}

export const useTheme = createGlobalState(() => {
  const stored = useLocalStorage<string>(THEME_STORAGE_KEY, "system");
  const prefersDark = usePreferredDark();

  const mode = computed<ThemeMode>(() => normalizeMode(stored.value));
  const isDark = computed(
    () =>
      mode.value === "dark" || (mode.value === "system" && prefersDark.value),
  );
  const theme = computed<Theme>(() => (isDark.value ? "dark" : "light"));

  watchEffect(
    () => {
      if (typeof document === "undefined") return;
      document.documentElement.classList.toggle("dark", isDark.value);
    },
    { flush: "sync" },
  );

  function set(next: ThemeMode): void {
    stored.value = normalizeMode(next);
  }

  return {
    mode,
    isDark,
    theme,
    set,
    toggle: () => set(isDark.value ? "light" : "dark"),
  };
});
