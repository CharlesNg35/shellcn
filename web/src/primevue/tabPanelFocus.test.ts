import { afterEach, describe, expect, it, vi } from "vitest";
import { onTabPanelFocus } from "./tabPanelFocus";

function setup(content: string) {
  document.body.innerHTML = `
    <div role="tablist"><button role="tab" id="t" aria-controls="p">Users</button></div>
    <div role="tabpanel" id="p" tabindex="0">${content}</div>
    <button id="after">after</button>`;
  const panel = document.getElementById("p")!;
  panel.addEventListener("focus", onTabPanelFocus);
  return panel;
}

function focusFromKeyboard(panel: HTMLElement, from: Element | null): void {
  vi.spyOn(panel, "matches").mockImplementation(
    (sel: string) => sel === ":focus-visible",
  );
  panel.dispatchEvent(new FocusEvent("focus", { relatedTarget: from }));
}

describe("tab panel focus", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = "";
  });

  it("passes Tab on to a panel's leading control", () => {
    const panel = setup('<button id="new">New user</button><p>Users list</p>');
    focusFromKeyboard(panel, document.getElementById("t"));
    expect(document.activeElement?.id).toBe("new");
  });

  it("returns Shift+Tab from that control to the tab", () => {
    const panel = setup('<button id="new">New user</button><p>Users list</p>');
    focusFromKeyboard(panel, document.getElementById("new"));
    expect(document.activeElement?.id).toBe("t");
  });

  it("keeps the stop when text comes before any control", () => {
    const panel = setup(
      "<dl><dt>Username</dt><dd>admin</dd></dl><button>Edit</button>",
    );
    panel.focus();
    focusFromKeyboard(panel, document.getElementById("t"));
    expect(document.activeElement).toBe(panel);
  });

  it("leaves a mouse click on the panel alone", () => {
    const panel = setup('<button id="new">New user</button>');
    vi.spyOn(panel, "matches").mockReturnValue(false);
    panel.focus();
    expect(document.activeElement).toBe(panel);
  });
});
