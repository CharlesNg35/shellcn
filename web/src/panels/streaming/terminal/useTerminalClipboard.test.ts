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

describe("useTerminalClipboard on a plain-HTTP page", () => {
  const execCommand = vi.fn(() => true);

  beforeEach(() => {
    addToast.mockReset();
    vi.stubGlobal("isSecureContext", false);
    Object.defineProperty(navigator, "clipboard", {
      value: undefined,
      configurable: true,
    });
    document.execCommand = execCommand;
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    execCommand.mockClear();
  });

  it("copies through the legacy fallback and keeps terminal focus", async () => {
    const { clipboard, focus, scope } = setup("selected text");
    await clipboard.copy();
    expect(execCommand).toHaveBeenCalledWith("copy");
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({ severity: "success", summary: "Copied" }),
    );
    expect(focus).toHaveBeenCalled();
    scope.stop();
  });

  it("copies on select without the async clipboard API", async () => {
    const { clipboard, scope } = setup("");
    await clipboard.copySilently("picked");
    expect(execCommand).toHaveBeenCalledWith("copy");
    scope.stop();
  });

  it("reports that reading the clipboard needs the paste shortcut", () => {
    const { clipboard, scope } = setup("");
    expect(clipboard.canRead.value).toBe(false);
    scope.stop();
  });
});
