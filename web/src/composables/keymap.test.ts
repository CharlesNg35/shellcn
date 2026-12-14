import { describe, expect, it } from "vitest";
import { KeyCommand, matchKey, shortcutHelp, shortcutKeys } from "./keymap";
import {
  shortcutLabel,
  TerminalCommand,
} from "@/panels/streaming/terminal/keymap";

function press(
  init: KeyboardEventInit & { code?: string },
  target?: Element,
  mac = false,
): ReturnType<typeof matchKey> {
  const event = new KeyboardEvent("keydown", { bubbles: true, ...init });
  if (target) {
    Object.defineProperty(event, "target", { value: target });
  }
  return matchKey(event, mac);
}

function inside(selector: string, tag = "div"): Element {
  const host = document.createElement("div");
  host.className = selector;
  const child = document.createElement(tag);
  host.appendChild(child);
  document.body.appendChild(host);
  return child;
}

const input = () => document.createElement("input");

describe("keymap on Windows and Linux", () => {
  it("opens the palette with Ctrl+K and Ctrl+Shift+P", () => {
    expect(press({ key: "k", ctrlKey: true })?.command).toBe(
      KeyCommand.Palette,
    );
    expect(press({ key: "P", ctrlKey: true, shiftKey: true })?.command).toBe(
      KeyCommand.Palette,
    );
  });

  it("never takes keys from a terminal, editor or desktop", () => {
    expect(press({ key: "k", ctrlKey: true }, inside("xterm"))).toBeNull();
    expect(press({ key: "k", ctrlKey: true }, inside("cm-editor"))).toBeNull();
    // ^L clears the shell's screen; the panel's Location command never takes it.
    expect(press({ key: "l", ctrlKey: true }, inside("xterm"))).toBeNull();
    expect(press({ key: "l", ctrlKey: true })?.command).toBe(
      KeyCommand.Location,
    );
    expect(
      press({ key: "w", code: "KeyW", altKey: true }, inside("x", "canvas")),
    ).toBeNull();
  });

  it("keeps Ctrl+Shift+P as the way out of a focused terminal", () => {
    expect(
      press({ key: "P", ctrlKey: true, shiftKey: true }, inside("xterm"))
        ?.command,
    ).toBe(KeyCommand.Palette);
  });

  it("shows the cheat sheet on ? outside text fields only", () => {
    expect(press({ key: "?", shiftKey: true })?.command).toBe(
      KeyCommand.Shortcuts,
    );
    expect(press({ key: "?", shiftKey: true }, input())).toBeNull();
  });

  it("maps Alt tab shortcuts by physical key outside text fields", () => {
    expect(press({ key: "w", code: "KeyW", altKey: true })?.command).toBe(
      KeyCommand.CloseTab,
    );
    expect(press({ key: "3", code: "Digit3", altKey: true })).toEqual({
      command: KeyCommand.NthTab,
      arg: 3,
    });
    expect(press({ key: "Tab", ctrlKey: true, shiftKey: true })?.command).toBe(
      KeyCommand.PrevTab,
    );
    expect(
      press({ key: "]", code: "BracketRight", altKey: true })?.command,
    ).toBe(KeyCommand.NextTab);
    expect(press({ key: "\\", code: "Backslash", altKey: true })?.command).toBe(
      KeyCommand.ToggleTree,
    );
    expect(press({ key: ".", code: "Period", altKey: true })?.command).toBe(
      KeyCommand.MoveTab,
    );
    expect(press({ key: ",", code: "Comma", altKey: true })?.command).toBe(
      KeyCommand.NextPane,
    );
    expect(
      press({ key: ".", code: "Period", ctrlKey: true }, undefined, true)
        ?.command,
    ).toBe(KeyCommand.MoveTab);
  });

  it("leaves Alt chords to text fields, where AltGr types characters", () => {
    expect(press({ key: "w", code: "KeyW", altKey: true }, input())).toBeNull();
    expect(
      press({ key: "[", code: "Digit8", altKey: true }, input()),
    ).toBeNull();
  });
});

describe("keymap on macOS", () => {
  it("uses ⌘ for the palette and sidebar", () => {
    expect(press({ key: "k", metaKey: true }, undefined, true)?.command).toBe(
      KeyCommand.Palette,
    );
    expect(press({ key: "k", ctrlKey: true }, undefined, true)).toBeNull();
    expect(
      press({ key: "P", metaKey: true, shiftKey: true }, inside("xterm"), true)
        ?.command,
    ).toBe(KeyCommand.Palette);
  });

  it("never acts on Option chords, which type characters", () => {
    for (const [key, code] of [
      ["[", "Digit5"],
      ["]", "Digit6"],
      ["|", "Digit7"],
      ["∑", "KeyW"],
      ["“", "BracketLeft"],
    ]) {
      expect(press({ key, code, altKey: true }, input(), true)).toBeNull();
      expect(press({ key, code, altKey: true }, undefined, true)).toBeNull();
    }
  });

  it("moves between tabs with Ctrl chords, which type nothing", () => {
    expect(
      press({ key: "w", code: "KeyW", ctrlKey: true }, undefined, true)
        ?.command,
    ).toBe(KeyCommand.CloseTab);
    expect(
      press({ key: "5", code: "Digit5", ctrlKey: true }, undefined, true),
    ).toEqual({ command: KeyCommand.NthTab, arg: 5 });
    expect(
      press({ key: "]", code: "BracketRight", ctrlKey: true }, input(), true)
        ?.command,
    ).toBe(KeyCommand.NextTab);
    expect(press({ key: "Tab", ctrlKey: true }, undefined, true)).toBeNull();
  });

  it("labels shortcuts the Mac way", () => {
    expect(shortcutKeys(true).palette).toBe("⌘ K");
    expect(shortcutKeys(true).closeTab).toBe("Ctrl W");
    expect(shortcutKeys(false).closeTab).toBe("Alt W");
    expect(
      shortcutHelp(true)
        .flatMap((s) => s.keys)
        .some((k) => k.includes("⌥")),
    ).toBe(false);
  });

  it("lists the terminal workspace shortcuts in the cheat sheet", () => {
    const terminal = shortcutHelp(false).filter(
      (s) => s.section === "Terminal",
    );
    expect(terminal.find((s) => s.label === "Split right")?.keys).toEqual([
      shortcutLabel(TerminalCommand.SplitRight, false),
    ]);
  });

  it("lists the grid keys that reach row and header controls", () => {
    const tables = shortcutHelp(true).filter((s) => s.section === "Tables");
    const keys = tables.flatMap((s) => s.keys);
    for (const k of ["F2", "Space", "Shift F10", "Alt ↓", "⌘ C"])
      expect(keys).toContain(k);
  });
});
