import { describe, expect, it } from "vitest";
import {
  isMacPlatform,
  shortcutLabel,
  TerminalCommand,
  terminalShortcut,
  terminalShortcutHelp,
} from "./keymap";

function key(
  code: string,
  mods: Partial<
    Record<"ctrlKey" | "shiftKey" | "altKey" | "metaKey", boolean>
  > = {},
  type = "keydown",
) {
  return {
    type,
    code,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    metaKey: false,
    ...mods,
  };
}

describe("terminalShortcut", () => {
  it("leaves the terminal with Ctrl+Shift+L, or ⇧⌘L where ⌘L is the browser's", () => {
    expect(
      terminalShortcut(
        { ...key("KeyL", { ctrlKey: true, shiftKey: true }), key: "L" },
        false,
      ),
    ).toBe(TerminalCommand.FocusToolbar);
    expect(
      terminalShortcut({ ...key("KeyL", { metaKey: true }), key: "l" }, true),
    ).toBeNull();
    expect(
      terminalShortcut(
        { ...key("KeyL", { metaKey: true, shiftKey: true }), key: "L" },
        true,
      ),
    ).toBe(TerminalCommand.FocusToolbar);
    expect(shortcutLabel(TerminalCommand.FocusToolbar, false)).toBe(
      "Ctrl+Shift+L",
    );
    expect(shortcutLabel(TerminalCommand.FocusToolbar, true)).toBe("⇧⌘L");
  });

  it("follows the letter the layout prints, not the physical key", () => {
    const ctrlShift = { ctrlKey: true, shiftKey: true };
    // Dvorak: the key labelled C sits where QWERTY has I, and KeyC prints J.
    expect(
      terminalShortcut({ ...key("KeyI", ctrlShift), key: "C" }, false),
    ).toBe(TerminalCommand.Copy);
    expect(
      terminalShortcut({ ...key("KeyC", ctrlShift), key: "J" }, false),
    ).toBeNull();
    // Non-Latin layouts print no Latin letter, so the physical key decides.
    expect(
      terminalShortcut({ ...key("KeyF", ctrlShift), key: "А" }, false),
    ).toBe(TerminalCommand.Find);
    // Shift changes punctuation, so zoom keys stay positional.
    expect(
      terminalShortcut({ ...key("Equal", ctrlShift), key: "+" }, false),
    ).toBe(TerminalCommand.ZoomIn);
  });

  it("leaves bare Ctrl chords to the shell", () => {
    for (const code of ["KeyF", "KeyC", "KeyV", "KeyK", "Minus", "Equal"]) {
      expect(terminalShortcut(key(code, { ctrlKey: true }), false)).toBeNull();
    }
  });

  it("claims Ctrl+Shift chords on Linux and Windows", () => {
    const ctrlShift = { ctrlKey: true, shiftKey: true };
    expect(terminalShortcut(key("KeyF", ctrlShift), false)).toBe(
      TerminalCommand.Find,
    );
    expect(terminalShortcut(key("KeyC", ctrlShift), false)).toBe(
      TerminalCommand.Copy,
    );
    expect(terminalShortcut(key("KeyV", ctrlShift), false)).toBe(
      TerminalCommand.Paste,
    );
    expect(terminalShortcut(key("Equal", ctrlShift), false)).toBe(
      TerminalCommand.ZoomIn,
    );
    expect(terminalShortcut(key("Minus", ctrlShift), false)).toBe(
      TerminalCommand.ZoomOut,
    );
    expect(terminalShortcut(key("Digit0", ctrlShift), false)).toBe(
      TerminalCommand.ZoomReset,
    );
  });

  it("uses Cmd on macOS and leaves native copy/paste alone", () => {
    expect(terminalShortcut(key("KeyF", { metaKey: true }), true)).toBe(
      TerminalCommand.Find,
    );
    expect(terminalShortcut(key("KeyK", { metaKey: true }), true)).toBe(
      TerminalCommand.Clear,
    );
    expect(terminalShortcut(key("KeyC", { metaKey: true }), true)).toBeNull();
    expect(terminalShortcut(key("KeyV", { metaKey: true }), true)).toBeNull();
    expect(terminalShortcut(key("KeyF", { ctrlKey: true }), true)).toBeNull();
  });

  it("binds grid pane commands, with ⇧ on macOS where ⌘X would cut", () => {
    const ctrlShift = { ctrlKey: true, shiftKey: true };
    expect(
      terminalShortcut({ ...key("KeyD", ctrlShift), key: "D" }, false),
    ).toBe(TerminalCommand.SplitRight);
    expect(
      terminalShortcut({ ...key("KeyE", ctrlShift), key: "E" }, false),
    ).toBe(TerminalCommand.SplitDown);
    expect(
      terminalShortcut({ ...key("BracketRight", ctrlShift), key: "}" }, false),
    ).toBe(TerminalCommand.NextPane);
    expect(
      terminalShortcut({ ...key("BracketLeft", ctrlShift), key: "{" }, false),
    ).toBe(TerminalCommand.PreviousPane);
    expect(
      terminalShortcut({ ...key("KeyB", ctrlShift), key: "B" }, false),
    ).toBe(TerminalCommand.Broadcast);
    expect(
      terminalShortcut({ ...key("KeyX", { metaKey: true }), key: "x" }, true),
    ).toBeNull();
    expect(
      terminalShortcut(
        { ...key("KeyX", { metaKey: true, shiftKey: true }), key: "X" },
        true,
      ),
    ).toBe(TerminalCommand.ClosePane);
    expect(shortcutLabel(TerminalCommand.ClosePane, true)).toBe("⇧⌘X");
    expect(shortcutLabel(TerminalCommand.NextPane, false)).toBe("Ctrl+Shift+]");
  });

  it("ignores keyup, Alt chords and unbound keys", () => {
    const ctrlShift = { ctrlKey: true, shiftKey: true };
    expect(terminalShortcut(key("KeyF", ctrlShift, "keyup"), false)).toBeNull();
    expect(
      terminalShortcut(key("KeyF", { ...ctrlShift, altKey: true }), false),
    ).toBeNull();
    expect(terminalShortcut(key("KeyQ", ctrlShift), false)).toBeNull();
  });
});

describe("shortcut labels and platform", () => {
  it("formats per platform", () => {
    expect(shortcutLabel(TerminalCommand.Find, false)).toBe("Ctrl+Shift+F");
    expect(shortcutLabel(TerminalCommand.Find, true)).toBe("⌘F");
  });

  it("detects macOS", () => {
    expect(isMacPlatform({ platform: "MacIntel", userAgent: "" })).toBe(true);
    expect(isMacPlatform({ platform: "Linux x86_64", userAgent: "" })).toBe(
      false,
    );
  });
});

describe("terminal shortcut help", () => {
  it("claims the workspace keys with Ctrl+Shift, never a bare Ctrl chord", () => {
    const shift = (code: string) =>
      key(code, { ctrlKey: true, shiftKey: true });
    expect(terminalShortcut(shift("Enter"), false)).toBe(
      TerminalCommand.NewTab,
    );
    expect(terminalShortcut(shift("PageDown"), false)).toBe(
      TerminalCommand.NextTab,
    );
    expect(terminalShortcut(shift("PageUp"), false)).toBe(
      TerminalCommand.PreviousTab,
    );
    expect(terminalShortcut(shift("KeyZ"), false)).toBe(
      TerminalCommand.Maximize,
    );
    expect(terminalShortcut(shift("KeyG"), false)).toBe(
      TerminalCommand.Snippets,
    );
    expect(terminalShortcut(key("KeyG", { ctrlKey: true }), false)).toBeNull();
  });

  it("lists every key in the app cheat sheet's shape, snippets only when offered", () => {
    const help = terminalShortcutHelp(false);
    expect(help.every((entry) => entry.section === "Terminal")).toBe(true);
    expect(help.find((e) => e.label === "Maximize pane")?.keys).toEqual([
      "Ctrl+Shift+Z",
    ]);
    expect(
      terminalShortcutHelp(false, { snippets: false }).some(
        (e) => e.label === "Insert a snippet",
      ),
    ).toBe(false);
    expect(
      terminalShortcutHelp(true).find((e) => e.label === "Copy selection")
        ?.keys,
    ).toEqual(["⌘C"]);
  });
});
