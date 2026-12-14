import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  handOverProxyCode,
  openInNewTab,
  PROXY_HANDSHAKE_MS,
} from "./proxyHandshake";

const URL_ = "https://c1.proxy.test/__shellcn/proxy-auth?next=%2Fx";
const ORIGIN = "https://c1.proxy.test";
const READY = { type: "shellcn.proxy-auth.ready" };

function ready(source: unknown, origin = ORIGIN, data: unknown = READY) {
  window.dispatchEvent(
    new MessageEvent("message", { source: source as Window, origin, data }),
  );
}

// A real window, since a message event only takes a window as its source.
function fakeWindow() {
  const frame = document.createElement("iframe");
  document.body.append(frame);
  const win = frame.contentWindow!;
  const postMessage = vi.spyOn(win, "postMessage").mockImplementation(() => {});
  return Object.assign(win, { postMessage });
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("handOverProxyCode", () => {
  it("posts the code once, to the proxy origin only, when its own window is ready", () => {
    const win = fakeWindow();
    handOverProxyCode(() => win, URL_, "k");
    ready(win);
    ready(win);
    expect(win.postMessage).toHaveBeenCalledOnce();
    expect(win.postMessage).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.code", code: "k" },
      ORIGIN,
    );
  });

  it.each([
    ["another window", () => fakeWindow(), ORIGIN, READY],
    ["another origin", null, "https://evil.test", READY],
    ["a sibling proxy host", null, "https://c2.proxy.test", READY],
    ["a message that is not ready", null, ORIGIN, { type: "other" }],
  ])("ignores %s", (_, source, origin, data) => {
    const win = fakeWindow();
    handOverProxyCode(() => win, URL_, "k");
    ready(source ? source() : win, origin, data);
    expect(win.postMessage).not.toHaveBeenCalled();
  });

  it("stops waiting when stopped or after the code has expired", () => {
    const a = fakeWindow();
    handOverProxyCode(() => a, URL_, "a")();
    ready(a);
    const b = fakeWindow();
    handOverProxyCode(() => b, URL_, "b");
    vi.advanceTimersByTime(PROXY_HANDSHAKE_MS);
    ready(b);
    expect(a.postMessage).not.toHaveBeenCalled();
    expect(b.postMessage).not.toHaveBeenCalled();
  });
});

describe("openInNewTab", () => {
  it("opens anything but a proxy opening without an opener", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    openInNewTab({ url: "https://example.test/" });
    expect(open).toHaveBeenCalledWith(
      "https://example.test/",
      "_blank",
      "noopener,noreferrer",
    );
  });

  it("keeps the opener of a proxy opening for its handshake", () => {
    const tab = fakeWindow();
    const open = vi.spyOn(window, "open").mockReturnValue(tab);
    openInNewTab({ url: URL_, code: "k" });
    expect(open).toHaveBeenCalledWith(URL_, "_blank");
    ready(tab);
    expect(tab.postMessage).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.code", code: "k" },
      ORIGIN,
    );
  });
});
