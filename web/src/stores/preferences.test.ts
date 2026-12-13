import { beforeEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { createPinia, setActivePinia } from "pinia";
import {
  DEFAULT_PREFERENCES,
  sanitizePreferences,
  usePreferencesStore,
} from "./preferences";
import { useTerminalPreferences } from "../panels/streaming/terminal/preferences";

beforeEach(() => {
  setActivePinia(createPinia());
  usePreferencesStore().reset();
});

describe("sanitizePreferences", () => {
  it("falls back to defaults for values outside the offered choices", () => {
    expect(
      sanitizePreferences({
        density: "huge" as never,
        defaultPageSize: 7 as never,
        dateFormat: "nope" as never,
        timeZone: "Mars/Olympus",
        editorKeymap: "nano" as never,
      }),
    ).toEqual(DEFAULT_PREFERENCES);
  });

  it("keeps valid IANA zones and the local/utc sentinels", () => {
    expect(sanitizePreferences({ timeZone: "Europe/Paris" }).timeZone).toBe(
      "Europe/Paris",
    );
    expect(sanitizePreferences({ timeZone: "utc" }).timeZone).toBe("utc");
  });
});

describe("usePreferencesStore", () => {
  it("persists changes and exposes them to readers", async () => {
    const prefs = usePreferencesStore();
    prefs.defaultPageSize = 250;
    prefs.dateFormat = "iso";
    await nextTick();
    const stored = JSON.parse(localStorage.getItem("shellcn.preferences")!);
    expect(stored.defaultPageSize).toBe(250);
    expect(stored.dateFormat).toBe("iso");
    expect(prefs.defaultPageSize).toBe(250);
  });

  it("applies density to the document element", async () => {
    const prefs = usePreferencesStore();
    prefs.density = "compact";
    await nextTick();
    expect(document.documentElement.dataset.density).toBe("compact");
  });

  it("proxies terminal font settings onto the terminal preferences", () => {
    const prefs = usePreferencesStore();
    prefs.terminalFontSize = 18;
    prefs.terminalFontFamily = "  Fira Code ";
    const terminal = useTerminalPreferences();
    expect(terminal.fontSize.value).toBe(18);
    expect(terminal.fontFamily.value).toBe("Fira Code");
  });

  it("proxies the theme mode onto useTheme", async () => {
    const prefs = usePreferencesStore();
    prefs.theme = "dark";
    await nextTick();
    expect(localStorage.getItem("shellcn.theme")).toBe("dark");
    expect(prefs.theme).toBe("dark");
  });

  it("reset restores every default", () => {
    const prefs = usePreferencesStore();
    prefs.density = "compact";
    prefs.editorKeymap = "vim";
    prefs.theme = "light";
    prefs.terminalFontSize = 20;
    prefs.reset();
    expect(prefs.density).toBe("comfortable");
    expect(prefs.editorKeymap).toBe("default");
    expect(prefs.theme).toBe("system");
    expect(prefs.terminalFontSize).toBe(14);
  });
});
