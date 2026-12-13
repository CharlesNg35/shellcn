import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";

type Listener = (event: { matches: boolean }) => void;

function fakeColorScheme(initialDark: boolean) {
  const listeners = new Set<Listener>();
  const mql = {
    matches: initialDark,
    media: "(prefers-color-scheme: dark)",
    addEventListener: (_: string, cb: Listener) => listeners.add(cb),
    removeEventListener: (_: string, cb: Listener) => listeners.delete(cb),
    addListener: (cb: Listener) => listeners.add(cb),
    removeListener: (cb: Listener) => listeners.delete(cb),
  };
  window.matchMedia = vi.fn(() => mql) as unknown as typeof window.matchMedia;
  return {
    setDark(dark: boolean) {
      mql.matches = dark;
      for (const cb of listeners) cb({ matches: dark });
    },
  };
}

async function loadTheme() {
  vi.resetModules();
  return (await import("./useTheme")).useTheme();
}

const originalMatchMedia = window.matchMedia;

beforeEach(() => {
  localStorage.clear();
  document.documentElement.classList.remove("dark");
});

afterEach(() => {
  window.matchMedia = originalMatchMedia;
});

describe("useTheme", () => {
  it("defaults to System and follows the OS scheme live", async () => {
    const scheme = fakeColorScheme(false);
    const theme = await loadTheme();
    expect(theme.mode.value).toBe("system");
    expect(theme.isDark.value).toBe(false);
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    scheme.setDark(true);
    await nextTick();
    expect(theme.isDark.value).toBe(true);
    expect(theme.theme.value).toBe("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("pins an explicit choice regardless of the OS scheme", async () => {
    const scheme = fakeColorScheme(true);
    const theme = await loadTheme();
    theme.set("light");
    await nextTick();
    expect(theme.isDark.value).toBe(false);
    expect(localStorage.getItem("shellcn.theme")).toBe("light");

    scheme.setDark(false);
    theme.set("dark");
    await nextTick();
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  it("reads the raw stored value index.html uses before first paint", async () => {
    fakeColorScheme(false);
    localStorage.setItem("shellcn.theme", "dark");
    const theme = await loadTheme();
    expect(theme.mode.value).toBe("dark");
    expect(theme.isDark.value).toBe(true);
  });

  it("treats an unknown stored value as System", async () => {
    fakeColorScheme(true);
    localStorage.setItem("shellcn.theme", "neon");
    const theme = await loadTheme();
    expect(theme.mode.value).toBe("system");
    expect(theme.isDark.value).toBe(true);
  });

  it("toggle flips the effective scheme to an explicit mode", async () => {
    fakeColorScheme(true);
    const theme = await loadTheme();
    theme.toggle();
    await nextTick();
    expect(theme.mode.value).toBe("light");
  });
});
