import { afterEach, describe, expect, it, vi } from "vitest";
import { connectNoVNCDesktop } from "./novncClient";

vi.mock("@novnc/novnc", () => ({
  default: class {
    addEventListener() {}
    disconnect() {}
  },
}));

const sockets: string[] = [];

class FakeSocket {
  binaryType = "";
  constructor(url: string) {
    sockets.push(url);
  }
  addEventListener() {}
  send() {}
}

afterEach(() => {
  sockets.length = 0;
  vi.unstubAllGlobals();
});

function options(signal?: AbortSignal) {
  return {
    target: document.createElement("div"),
    url: "ws://host/desktop",
    config: {},
    hooks: { status: () => {}, error: () => {} },
    signal,
  };
}

describe("noVNC client", () => {
  it("opens no socket once the attempt was abandoned", async () => {
    vi.stubGlobal("WebSocket", FakeSocket);
    const abort = new AbortController();
    const pending = connectNoVNCDesktop(options(abort.signal));
    abort.abort();

    await expect(pending).rejects.toThrow();
    expect(sockets).toEqual([]);
  });

  it("opens the socket for a live attempt", async () => {
    vi.stubGlobal("WebSocket", FakeSocket);
    await connectNoVNCDesktop(options(new AbortController().signal));

    expect(sockets).toEqual(["ws://host/desktop"]);
  });
});
