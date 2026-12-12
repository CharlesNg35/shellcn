import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, shallowRef } from "vue";
import type { Terminal } from "@xterm/xterm";
import { useTerminalClipboard } from "./useTerminalClipboard";

const addToast = vi.fn();
vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: addToast }),
}));

function setup(selection: string) {
  const focus = vi.fn();
  const term = shallowRef({
    getSelection: () => selection,
    focus,
    paste: vi.fn(),
  } as unknown as Terminal);
  const scope = effectScope();
  const clipboard = scope.run(() =>
    useTerminalClipboard(term, () => "Ctrl+Shift+V"),
  )!;
  return { clipboard, focus, scope };
}

// Stands in for the browser: execCommand("copy") fires a copy event whose
// clipboardData a listener may fill, and reports whether the command ran.
function fakeCopyCommand(result: boolean) {
  const copied: string[] = [];
  const execCommand = vi.fn((command: string) => {
    if (command !== "copy") return false;
    if (!result) return false;
    const data = new Map<string, string>();
    const event = Object.assign(
      new Event("copy", { bubbles: true, cancelable: true }),
      {
        clipboardData: {
          setData: (type: string, value: string) => data.set(type, value),
        },
      },
    );
    document.activeElement?.dispatchEvent(event);
    const text = data.get("text/plain");
    if (text !== undefined) copied.push(text);
    return true;
  });
  document.execCommand = execCommand;
  return { execCommand, copied };
}

describe("useTerminalClipboard on a plain-HTTP page", () => {
  let focused: HTMLTextAreaElement;

  beforeEach(() => {
    addToast.mockReset();
    vi.stubGlobal("isSecureContext", false);
    Object.defineProperty(navigator, "clipboard", {
      value: undefined,
      configurable: true,
    });
    focused = document.createElement("textarea");
    document.body.appendChild(focused);
    focused.focus();
  });

  afterEach(() => {
    focused.remove();
    vi.unstubAllGlobals();
  });

  it("copies through the copy command without moving focus", async () => {
    const { copied } = fakeCopyCommand(true);
    const { clipboard, scope } = setup("selected text");
    const focusChanges = vi.fn();
    document.addEventListener("focusin", focusChanges);
    await clipboard.copy();
    document.removeEventListener("focusin", focusChanges);
    expect(copied).toEqual(["selected text"]);
    expect(document.activeElement).toBe(focused);
    expect(focusChanges).not.toHaveBeenCalled();
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({ severity: "success", summary: "Copied" }),
    );
    scope.stop();
  });

  it("reports a failed copy instead of claiming success", async () => {
    fakeCopyCommand(false);
    const { clipboard, scope } = setup("selected text");
    await clipboard.copy();
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({ severity: "error", summary: "Copy failed" }),
    );
    expect(addToast).not.toHaveBeenCalledWith(
      expect.objectContaining({ summary: "Copied" }),
    );
    scope.stop();
  });

  it("copies on select without the async clipboard API", async () => {
    const { copied } = fakeCopyCommand(true);
    const { clipboard, scope } = setup("");
    await clipboard.copySilently("picked");
    expect(copied).toEqual(["picked"]);
    expect(document.activeElement).toBe(focused);
    scope.stop();
  });

  it("reports that reading the clipboard needs the paste shortcut", () => {
    const { clipboard, scope } = setup("");
    expect(clipboard.canRead.value).toBe(false);
    scope.stop();
  });
});

describe("useTerminalClipboard on a secure page", () => {
  const writeText = vi.fn();

  beforeEach(() => {
    addToast.mockReset();
    writeText.mockReset();
    vi.stubGlobal("isSecureContext", true);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText, readText: vi.fn() },
      configurable: true,
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("writes through the async clipboard API", async () => {
    writeText.mockResolvedValue(undefined);
    const { execCommand } = fakeCopyCommand(true);
    const { clipboard, scope } = setup("selected text");
    await clipboard.copy();
    expect(writeText).toHaveBeenCalledWith("selected text");
    expect(execCommand).not.toHaveBeenCalled();
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({ summary: "Copied" }),
    );
    scope.stop();
  });

  it("falls back to the copy command when the clipboard API refuses", async () => {
    writeText.mockRejectedValue(new DOMException("denied", "NotAllowedError"));
    const { copied } = fakeCopyCommand(true);
    const { clipboard, scope } = setup("selected text");
    await clipboard.copy();
    expect(copied).toEqual(["selected text"]);
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({ summary: "Copied" }),
    );
    scope.stop();
  });
});
