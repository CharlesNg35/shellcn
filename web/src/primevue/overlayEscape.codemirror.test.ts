import { afterEach, describe, expect, it, vi } from "vitest";
import { completionStatus, startCompletion } from "@codemirror/autocomplete";
import { createCodeMirrorEditor } from "@/codemirror";
import { installOverlayEscape } from "./overlayEscape";

describe("Escape in a CodeMirror completion list inside a dialog", () => {
  let dispose: () => void = () => {};

  afterEach(() => {
    dispose();
    document.body.innerHTML = "";
  });

  it("closes the list, and only the next Escape reaches the dialog", async () => {
    const dialog = document.body.appendChild(document.createElement("div"));
    dialog.setAttribute("data-pc-name", "dialog");
    const host = dialog.appendChild(document.createElement("div"));
    const editor = createCodeMirrorEditor(host, {
      value: "sel",
      language: "postgresql",
      completions: { items: [{ label: "select_me", type: "keyword" }] },
    });
    const { view } = editor;
    dispose = installOverlayEscape();
    const dialogEscape = vi.fn();
    document.addEventListener("keydown", dialogEscape);

    view.focus();
    view.dispatch({ selection: { anchor: 3 } });
    startCompletion(view);
    await vi.waitFor(() => expect(completionStatus(view.state)).toBe("active"));
    await vi.waitFor(() =>
      expect(view.contentDOM.getAttribute("aria-controls")).toBeTruthy(),
    );

    const escape = () =>
      view.contentDOM.dispatchEvent(
        new KeyboardEvent("keydown", {
          key: "Escape",
          code: "Escape",
          keyCode: 27,
          bubbles: true,
          cancelable: true,
        }),
      );
    escape();
    expect(completionStatus(view.state)).toBeNull();
    expect(dialogEscape).not.toHaveBeenCalled();

    escape();
    expect(dialogEscape).toHaveBeenCalledOnce();
    document.removeEventListener("keydown", dialogEscape);
    view.destroy();
  });
});
