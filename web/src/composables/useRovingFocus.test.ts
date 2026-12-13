import { afterEach, describe, expect, it } from "vitest";
import { ref } from "vue";
import { useRovingFocus } from "./useRovingFocus";

function setup(count = 3) {
  const root = document.createElement("div");
  for (let i = 0; i < count; i++) {
    const b = root.appendChild(document.createElement("button"));
    b.dataset.item = String(i);
  }
  document.body.appendChild(root);
  const roving = useRovingFocus(ref(root), "[data-item]");
  const buttons = [...root.querySelectorAll("button")];
  const press = (from: number, key: string) => {
    const event = new KeyboardEvent("keydown", { key, cancelable: true });
    Object.defineProperty(event, "target", { value: buttons[from] });
    roving.onKeydown(event);
    return event;
  };
  return { roving, buttons, press };
}

describe("useRovingFocus", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("keeps a single tab stop, on the first item to start with", () => {
    const { roving } = setup();
    expect([0, 1, 2].map((i) => roving.tabindex(i, 3))).toEqual([0, -1, -1]);
  });

  it("moves focus and the tab stop with the arrows, wrapping at the ends", () => {
    const { roving, buttons, press } = setup();
    expect(press(0, "ArrowRight").defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(buttons[1]);
    expect(roving.tabindex(1, 3)).toBe(0);
    press(1, "ArrowLeft");
    press(0, "ArrowLeft");
    expect(document.activeElement).toBe(buttons[2]);
  });

  it("jumps with Home and End and leaves other keys alone", () => {
    const { buttons, press } = setup();
    press(0, "End");
    expect(document.activeElement).toBe(buttons[2]);
    press(2, "Home");
    expect(document.activeElement).toBe(buttons[0]);
    expect(press(0, "Enter").defaultPrevented).toBe(false);
  });

  it("follows a pointer focus and stays in range when items go away", () => {
    const { roving, buttons } = setup();
    const focusin = new FocusEvent("focusin");
    Object.defineProperty(focusin, "target", { value: buttons[2] });
    roving.onFocusin(focusin);
    expect(roving.tabindex(2, 3)).toBe(0);
    expect(roving.tabindex(1, 2)).toBe(0);
  });
});
