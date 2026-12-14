import { afterEach, describe, expect, it } from "vitest";
import { ref } from "vue";
import { type RovingOrientation, useRovingFocus } from "./useRovingFocus";

function setup(count = 3, orientation?: RovingOrientation) {
  const root = document.createElement("div");
  for (let i = 0; i < count; i++) {
    const b = root.appendChild(document.createElement("button"));
    b.dataset.item = String(i);
  }
  document.body.appendChild(root);
  const roving = useRovingFocus(ref(root), "[data-item]", { orientation });
  roving.apply();
  const buttons = () => [...root.querySelectorAll("button")];
  const stops = () =>
    buttons().map((b) => Number(b.getAttribute("tabindex") ?? NaN));
  const press = (from: number, key: string) => {
    const event = new KeyboardEvent("keydown", { key, cancelable: true });
    Object.defineProperty(event, "target", { value: buttons()[from] });
    roving.onKeydown(event);
    return event;
  };
  return { root, roving, buttons, stops, press };
}

describe("useRovingFocus", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("keeps a single tab stop, on the first item to start with", () => {
    expect(setup().stops()).toEqual([0, -1, -1]);
  });

  it("keeps the stop on the first control while none was chosen, even one added late", () => {
    const { root, roving, stops } = setup(2);
    const late = document.createElement("button");
    late.dataset.item = "late";
    root.prepend(late);
    roving.apply();
    expect(stops()).toEqual([0, -1, -1]);
  });

  it("moves focus and the tab stop with the arrows, wrapping at the ends", () => {
    const { buttons, stops, press } = setup();
    expect(press(0, "ArrowRight").defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(buttons()[1]);
    expect(stops()).toEqual([-1, 0, -1]);
    press(1, "ArrowLeft");
    press(0, "ArrowLeft");
    expect(document.activeElement).toBe(buttons()[2]);
  });

  it("jumps with Home and End and leaves other keys alone", () => {
    const { buttons, press } = setup();
    press(0, "End");
    expect(document.activeElement).toBe(buttons()[2]);
    press(2, "Home");
    expect(document.activeElement).toBe(buttons()[0]);
    expect(press(0, "Enter").defaultPrevented).toBe(false);
  });

  it("leaves Up and Down to the control in a horizontal row", () => {
    const { buttons, stops, press } = setup(3, "horizontal");
    expect(press(0, "ArrowDown").defaultPrevented).toBe(false);
    expect(press(0, "ArrowUp").defaultPrevented).toBe(false);
    expect(stops()).toEqual([0, -1, -1]);
    press(0, "ArrowRight");
    expect(document.activeElement).toBe(buttons()[1]);
    press(1, "End");
    expect(document.activeElement).toBe(buttons()[2]);
  });

  it("leaves Left and Right to the control in a vertical list", () => {
    const { buttons, press } = setup(3, "vertical");
    expect(press(0, "ArrowRight").defaultPrevented).toBe(false);
    press(0, "ArrowDown");
    expect(document.activeElement).toBe(buttons()[1]);
  });

  it("follows a pointer focus", () => {
    const { roving, buttons, stops } = setup();
    const focusin = new FocusEvent("focusin");
    Object.defineProperty(focusin, "target", { value: buttons()[2] });
    roving.onFocusin(focusin);
    expect(stops()).toEqual([-1, -1, 0]);
  });

  it("keeps the stop on the same control when others come and go", () => {
    const { root, roving, buttons, stops, press } = setup();
    press(0, "End");
    root.insertBefore(
      document.createElement("button"),
      buttons()[0],
    ).dataset.item = "new";
    roving.apply();
    expect(stops()).toEqual([-1, -1, -1, 0]);
    buttons()[3].remove();
    roving.apply();
    expect(stops()).toEqual([0, -1, -1]);
  });

  it("skips disabled controls", () => {
    const { roving, buttons, stops, press } = setup();
    buttons()[0].disabled = true;
    roving.apply();
    expect(stops()).toEqual([-1, 0, -1]);
    press(1, "ArrowLeft");
    expect(document.activeElement).toBe(buttons()[2]);
  });
});
