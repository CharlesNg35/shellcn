import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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
});
