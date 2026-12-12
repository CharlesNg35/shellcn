import { afterEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { scrollbackMemoryHint, useTerminalPreferences } from "./preferences";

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

  it("states what a scrollback choice costs at the terminal's width", () => {
    expect(scrollbackMemoryHint(100_000, 120)).toBe(
      "About 137 MB per terminal at 120 columns; every split pane keeps its own.",
    );
    expect(scrollbackMemoryHint(1_000, 80)).toBe(
      "About 1 MB per terminal at 80 columns; every split pane keeps its own.",
    );
  });
});
