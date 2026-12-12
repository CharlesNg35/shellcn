import { afterEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { useTerminalPreferences } from "./preferences";

describe("useTerminalPreferences", () => {
  afterEach(() => useTerminalPreferences().reset());

  it("falls back to defaults for values the settings never offer", async () => {
    const prefs = useTerminalPreferences();
    prefs.update({
      cursorStyle: "beam" as never,
      scrollback: 7,
      fontSize: 400,
    });
    await nextTick();
    expect(prefs.preferences.value).toMatchObject({
      cursorStyle: "block",
      scrollback: 10_000,
      fontSize: 28,
    });
  });

  it("toggles the cursor blink and keeps other choices", async () => {
    const prefs = useTerminalPreferences();
    prefs.update({ cursorStyle: "underline" });
    prefs.toggle("cursorBlink");
    await nextTick();
    expect(prefs.display.value).toEqual({
      cursorStyle: "underline",
      cursorBlink: false,
      scrollback: 10_000,
    });
  });
});
