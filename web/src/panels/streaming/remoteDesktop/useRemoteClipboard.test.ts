import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CLIPBOARD_LIMIT_BYTES } from "./clipboardLimit";
import { useRemoteClipboard } from "./useRemoteClipboard";

describe("useRemoteClipboard", () => {
  const writeText = vi.fn(async () => {});
  const readText = vi.fn(async () => "local text");
  const sendClipboard = vi.fn();
  const target = { sendClipboard, typeText: vi.fn() };

  beforeEach(() => {
    vi.spyOn(document, "hasFocus").mockReturnValue(true);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText, readText },
    });
    Object.defineProperty(navigator, "permissions", {
      configurable: true,
      value: { query: async () => ({ state: "granted" }) },
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    writeText.mockClear();
    readText.mockClear();
    sendClipboard.mockClear();
  });

  it("never touches the local clipboard while auto-sync is off", async () => {
    const clip = useRemoteClipboard(
      () => target,
      () => false,
    );
    await clip.onRemoteCopy("remote secret");
    await clip.syncOnFocus();

    expect(clip.remoteText.value).toBe("remote secret");
    expect(writeText).not.toHaveBeenCalled();
    expect(readText).not.toHaveBeenCalled();
    expect(sendClipboard).not.toHaveBeenCalled();
  });

  it("mirrors both ways once auto-sync is turned on", async () => {
    const clip = useRemoteClipboard(
      () => target,
      () => true,
    );
    await clip.onRemoteCopy("remote text");
    await clip.syncOnFocus();

    expect(writeText).toHaveBeenCalledWith("remote text");
    expect(sendClipboard).toHaveBeenCalledWith("local text");
  });

  it("keeps manual sending available regardless of auto-sync", () => {
    const clip = useRemoteClipboard(
      () => target,
      () => false,
    );
    clip.send("typed by hand");
    expect(sendClipboard).toHaveBeenCalledWith("typed by hand");
  });

  it("shows an over-limit remote copy as too large instead of stale text", async () => {
    const clip = useRemoteClipboard(
      () => target,
      () => true,
    );
    await clip.onRemoteCopy("before");
    await clip.onRemoteCopy("x".repeat(CLIPBOARD_LIMIT_BYTES));
    expect(clip.remoteTooLarge.value).toBe(true);
    expect(clip.remoteText.value).toBe("");
    expect(writeText).toHaveBeenCalledTimes(1);
    await clip.onRemoteCopy("small again");
    expect(clip.remoteTooLarge.value).toBe(false);
    expect(clip.remoteText.value).toBe("small again");
  });

  it("refuses to send text over the limit", () => {
    const clip = useRemoteClipboard(
      () => target,
      () => false,
    );
    expect(clip.send("€".repeat(Math.floor(CLIPBOARD_LIMIT_BYTES / 3)))).toBe(
      true,
    );
    sendClipboard.mockClear();
    expect(
      clip.send("€".repeat(Math.floor(CLIPBOARD_LIMIT_BYTES / 3) + 1)),
    ).toBe(false);
    expect(clip.send("\n".repeat(CLIPBOARD_LIMIT_BYTES / 2))).toBe(false);
    expect(sendClipboard).not.toHaveBeenCalled();
    expect(clip.send("fits")).toBe(true);
    expect(sendClipboard).toHaveBeenCalledWith("fits");
  });
});
