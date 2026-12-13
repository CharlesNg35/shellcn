import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { claimEscape, installOverlayEscape } from "./overlayEscape";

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

  function openList(input: HTMLElement): HTMLElement {
    const list = document.createElement("ul");
    list.id = "suggestions";
    list.setAttribute("role", "listbox");
    document.body.appendChild(list);
    input.setAttribute("aria-controls", "suggestions");
    input.setAttribute("aria-expanded", "true");
    return list;
  }

  it("lets Escape close an open suggestions list without closing the dialog", () => {
    const input = dialog.querySelector("input")!;
    const list = openList(input);
    const ownHandler = vi.fn(() => {
      input.setAttribute("aria-expanded", "false");
      list.remove();
    });
    input.addEventListener("keydown", ownHandler);

    escapeOn(input);

    expect(ownHandler).toHaveBeenCalledOnce();
    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("closes a dialog whose combobox is always expanded over results laid out inside it", () => {
    const input = dialog.querySelector("input")!;
    const results = dialog.appendChild(document.createElement("ul"));
    results.id = "results";
    input.setAttribute("aria-controls", "results");
    input.setAttribute("aria-expanded", "true");

    escapeOn(input);

    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("closes the dialog when the expanded combobox's popup is gone or hidden", () => {
    const input = dialog.querySelector("input")!;
    input.setAttribute("aria-controls", "missing");
    input.setAttribute("aria-expanded", "true");
    escapeOn(input);
    expect(dialogEscape).toHaveBeenCalledTimes(1);

    openList(input).style.display = "none";
    escapeOn(input);
    expect(dialogEscape).toHaveBeenCalledTimes(2);
  });

  it("keeps an editor's completion list, floating inside the dialog, to itself", () => {
    const editor = dialog.appendChild(document.createElement("div"));
    editor.setAttribute("contenteditable", "true");
    editor.setAttribute("aria-haspopup", "listbox");
    editor.setAttribute("aria-controls", "completions");
    const tooltip = dialog.appendChild(document.createElement("div"));
    tooltip.style.position = "fixed";
    const list = tooltip.appendChild(document.createElement("ul"));
    list.id = "completions";

    escapeOn(editor);

    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("lets a button that opens a dialog pass Escape on", () => {
    const bell = document.createElement("button");
    bell.setAttribute("aria-haspopup", "dialog");
    bell.setAttribute("aria-expanded", "true");
    bell.setAttribute("aria-controls", "drawer");
    document.getElementById("app")!.appendChild(bell);
    const drawer = document.createElement("div");
    drawer.id = "drawer";
    document.body.appendChild(drawer);

    escapeOn(bell);

    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("still keeps Escape for a date picker, a combobox whose popup is a dialog", () => {
    const input = dialog.querySelector("input")!;
    input.setAttribute("aria-haspopup", "dialog");
    openList(input);
    escapeOn(input);
    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("closes the dialog once the list is already closed", () => {
    escapeOn(dialog.querySelector("input")!);
    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("hands the dialog an Escape that a closed select swallowed", async () => {
    vi.useFakeTimers();
    const input = dialog.querySelector("input")!;
    input.addEventListener("keydown", (e) => e.stopPropagation());

    escapeOn(input);
    expect(dialogEscape).not.toHaveBeenCalled();
    await vi.runAllTimersAsync();

    expect(dialogEscape).toHaveBeenCalledOnce();
    expect(dialogEscape.mock.calls[0][0].code).toBe("Escape");
    vi.useRealTimers();
  });

  it("keeps an Escape a closed combobox claimed for itself", async () => {
    vi.useFakeTimers();
    const input = dialog.querySelector("input")!;
    input.addEventListener("keydown", (e) => claimEscape(e));

    escapeOn(input);
    await vi.runAllTimersAsync();

    expect(dialogEscape).not.toHaveBeenCalled();
    vi.useRealTimers();
  });

  it("hands a popover the Escape that a closed select inside it swallowed", async () => {
    vi.useFakeTimers();
    dialog.remove();
    const popover = document.createElement("div");
    popover.setAttribute("data-pc-name", "popover");
    popover.innerHTML = '<input role="combobox" aria-expanded="false">';
    document.body.appendChild(popover);
    const input = popover.querySelector("input")!;
    input.addEventListener("keydown", (e) => e.stopPropagation());

    escapeOn(input);
    await vi.runAllTimersAsync();

    expect(dialogEscape).toHaveBeenCalledOnce();
    vi.useRealTimers();
  });

  it("closes the dialog only once when a closed select lets Escape through", async () => {
    vi.useFakeTimers();
    escapeOn(dialog.querySelector("input")!);
    await vi.runAllTimersAsync();
    expect(dialogEscape).toHaveBeenCalledOnce();
    vi.useRealTimers();
  });

  it("lets a button that opens a dialog pass Escape on", () => {
    const bell = document.createElement("button");
    bell.setAttribute("aria-haspopup", "dialog");
    bell.setAttribute("aria-expanded", "true");
    bell.setAttribute("aria-controls", "drawer");
    document.getElementById("app")!.appendChild(bell);
    const drawer = document.createElement("div");
    drawer.id = "drawer";
    document.body.appendChild(drawer);

    escapeOn(bell);

    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("still keeps Escape for a date picker, a combobox whose popup is a dialog", () => {
    const input = dialog.querySelector("input")!;
    input.setAttribute("aria-haspopup", "dialog");
    openList(input);
    escapeOn(input);
    expect(dialogEscape).not.toHaveBeenCalled();
  });

  it("passes Escape on from a closed select whose list is still fading out", () => {
    const input = dialog.querySelector("input")!;
    input.setAttribute("aria-haspopup", "listbox");
    openList(input);
    input.setAttribute("aria-expanded", "false");
    escapeOn(input);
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

  it("does not hold back Escape for a dialog that is mounted but hidden", () => {
    dialog.style.display = "none";
    const overlay = document.createElement("div");
    overlay.innerHTML = '<div tabindex="-1">Filters</div>';
    document.body.appendChild(overlay);

    escapeOn(overlay.firstElementChild!);

    expect(dialogEscape).toHaveBeenCalledOnce();
  });

  it("leaves other keys alone", () => {
    const input = dialog.querySelector("input")!;
    openList(input);
    input.dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }),
    );
    expect(dialogEscape).toHaveBeenCalledOnce();
  });
});
