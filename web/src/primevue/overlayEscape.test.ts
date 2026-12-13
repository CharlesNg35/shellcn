import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installOverlayEscape } from "./overlayEscape";

function escapeOn(target: Element): void {
  target.dispatchEvent(
    new KeyboardEvent("keydown", {
      key: "Escape",
      code: "Escape",
      bubbles: true,
    }),
  );
}

describe("installOverlayEscape", () => {
  let dispose: () => void;
  let dialogEscape: ReturnType<typeof vi.fn<(e: KeyboardEvent) => void>>;
  let dialog: HTMLElement;

  beforeEach(() => {
    document.body.innerHTML = '<div id="app"><button>page</button></div>';
    dialog = document.createElement("div");
    dialog.setAttribute("data-pc-name", "dialog");
    dialog.innerHTML =
      '<input role="combobox" aria-expanded="false"><button>Save</button>';
    document.body.appendChild(dialog);
    dispose = installOverlayEscape();
    dialogEscape = vi.fn<(e: KeyboardEvent) => void>();
    document.addEventListener("keydown", dialogEscape);
  });

  afterEach(() => {
    document.removeEventListener("keydown", dialogEscape);
    dispose();
    document.body.innerHTML = "";
  });

  it("lets Escape close an open suggestions list without closing the dialog", () => {
    const input = dialog.querySelector("input")!;
    const ownHandler = vi.fn(() =>
      input.setAttribute("aria-expanded", "false"),
    );
    input.addEventListener("keydown", ownHandler);
    input.setAttribute("aria-expanded", "true");

    escapeOn(input);

    expect(ownHandler).toHaveBeenCalledOnce();
    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("closes the dialog once the list is already closed", () => {
    escapeOn(dialog.querySelector("input")!);
    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("closes the dialog from its own controls", () => {
    escapeOn(dialog.querySelector("button")!);
    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("keeps a menu, date panel or popover appended to the body to itself", () => {
    const overlay = document.createElement("ul");
    overlay.innerHTML = '<li tabindex="0">Item</li>';
    document.body.appendChild(overlay);

    escapeOn(overlay.querySelector("li")!);

    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("does not hold back Escape when no dialog is open", () => {
    dialog.remove();
    const overlay = document.createElement("ul");
    overlay.innerHTML = '<li tabindex="0">Item</li>';
    document.body.appendChild(overlay);

    escapeOn(overlay.querySelector("li")!);

    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("leaves other keys alone", () => {
    const input = dialog.querySelector("input")!;
    input.setAttribute("aria-expanded", "true");
    input.dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
    );
    expect(dialogEscape).toHaveBeenCalledOnce();
  });
});
