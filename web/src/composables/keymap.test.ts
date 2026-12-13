import { describe, expect, it } from "vitest";
import { KeyCommand, matchKey } from "./keymap";

function press(
  init: KeyboardEventInit & { code?: string },
  target?: Element,
): ReturnType<typeof matchKey> {
  const event = new KeyboardEvent("keydown", { bubbles: true, ...init });
  if (target) {
    Object.defineProperty(event, "target", { value: target });
  }
  return matchKey(event);
}

function inside(selector: string, tag = "div"): Element {
  const host = document.createElement("div");
  host.className = selector;
  const child = document.createElement(tag);
  host.appendChild(child);
  document.body.appendChild(host);
  return child;
}

describe("keymap", () => {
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
    const input = document.createElement("input");
    expect(press({ key: "?", shiftKey: true }, input)).toBeNull();
  });

  it("maps tab shortcuts by physical key", () => {
    expect(press({ key: "∑", code: "KeyW", altKey: true })?.command).toBe(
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
  });
});
