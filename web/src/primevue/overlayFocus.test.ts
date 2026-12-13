import { afterEach, describe, expect, it } from "vitest";
import {
  focusIntoPopover,
  rememberDrawerOpener,
  returnDrawerFocus,
} from "./overlayFocus";

function setup() {
  const opener = document.body.appendChild(document.createElement("button"));
  const other = document.body.appendChild(document.createElement("button"));
  const drawer = document.body.appendChild(document.createElement("div"));
  const inside = drawer.appendChild(document.createElement("button"));
  return { opener, other, drawer, inside };
}

describe("drawer focus return", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("hands focus back to the control that opened the drawer", () => {
    const { opener, drawer, inside } = setup();
    opener.focus();
    rememberDrawerOpener(drawer);
    inside.focus();
    inside.remove();
    returnDrawerFocus(drawer);
    expect(document.activeElement).toBe(opener);
  });

  it("leaves focus where the user moved it", () => {
    const { opener, other, drawer } = setup();
    opener.focus();
    rememberDrawerOpener(drawer);
    other.focus();
    returnDrawerFocus(drawer);
    expect(document.activeElement).toBe(other);
  });

  it("does nothing when the opener is gone", () => {
    const { opener, drawer } = setup();
    opener.focus();
    rememberDrawerOpener(drawer);
    opener.remove();
    (document.activeElement as HTMLElement | null)?.blur();
    returnDrawerFocus(drawer);
    expect(document.activeElement).toBe(document.body);
  });
});

describe("popover focus", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("moves focus to the popover's first control when nothing inside has it", () => {
    const trigger = document.body.appendChild(document.createElement("button"));
    const popover = document.body.appendChild(document.createElement("div"));
    popover.innerHTML =
      '<span>Filters</span><button disabled>x</button><input id="from"><button>Reset</button>';
    trigger.focus();
    focusIntoPopover(popover);
    expect(document.activeElement?.id).toBe("from");
  });

  it("focuses the popover itself when a picker that opens on focus comes first", () => {
    const popover = document.body.appendChild(document.createElement("div"));
    popover.innerHTML =
      '<span tabindex="0" data-p-hidden-focusable="true"></span><div data-pc-section="content"><input id="date" role="combobox" aria-expanded="false"><button>Apply</button></div>';
    const content = popover.querySelector("[data-pc-section=content]")!;
    focusIntoPopover(popover);
    expect(document.activeElement).toBe(content);
    expect(content.getAttribute("tabindex")).toBe("-1");
  });

  it("keeps an autofocused control and leaves popovers without controls alone", () => {
    const popover = document.body.appendChild(document.createElement("div"));
    popover.innerHTML = '<input id="a"><input id="b">';
    (popover.querySelector("#b") as HTMLElement).focus();
    focusIntoPopover(popover);
    expect(document.activeElement?.id).toBe("b");

    const info = document.body.appendChild(document.createElement("div"));
    info.textContent = "Read only";
    const trigger = document.body.appendChild(document.createElement("button"));
    trigger.focus();
    focusIntoPopover(info);
    expect(document.activeElement).toBe(trigger);
  });
});
