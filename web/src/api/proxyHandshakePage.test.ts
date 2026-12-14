import { afterEach, describe, expect, it, vi } from "vitest";
import script from "../../../internal/server/proxy_handshake.js?raw";

const NEXT = "/api/connections/c1/proxy/app";

interface Page {
  self: Record<string, unknown> & { opener: unknown };
  replace: ReturnType<typeof vi.fn>;
  fetch: ReturnType<typeof vi.fn>;
  note: { textContent: string };
  deliver: (event: Partial<MessageEvent>) => Promise<void>;
}

// Runs the handshake page's script against a fake window it was opened from.
function load(opener: unknown, ok = true): Page {
  const listeners: ((e: Partial<MessageEvent>) => Promise<void>)[] = [];
  const note = { textContent: "" };
  const replace = vi.fn();
  const fetch = vi.fn(async () => ({ ok }));
  const self: Page["self"] = { opener };
  self.parent = self;
  new Function(
    "window",
    "location",
    "document",
    "addEventListener",
    "fetch",
    script,
  )(
    self,
    {
      href: `https://c1.proxy.test/__shellcn/proxy-auth?next=${encodeURIComponent(NEXT)}`,
      pathname: "/__shellcn/proxy-auth",
      replace,
    },
    { getElementById: () => note },
    (_: string, fn: (e: Partial<MessageEvent>) => Promise<void>) =>
      listeners.push(fn),
    fetch,
  );
  return {
    self,
    replace,
    fetch,
    note,
    deliver: async (e) => {
      for (const fn of listeners) await fn(e);
    },
  };
}

const app = () => ({ postMessage: vi.fn() });
const code = (c = "k") => ({ type: "shellcn.proxy-auth.code", code: c });

afterEach(() => vi.useRealTimers());

describe("proxy handshake page", () => {
  it("announces itself to its opener and redeems the code it sends", async () => {
    const opener = app();
    const page = load(opener);
    expect(opener.postMessage).toHaveBeenCalledWith(
      { type: "shellcn.proxy-auth.ready" },
      "*",
    );
    await page.deliver({
      source: opener as never,
      origin: "https://app.test",
      data: code(),
    });
    expect(page.fetch).toHaveBeenCalledOnce();
    const [path, init] = page.fetch.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(path).toBe("/__shellcn/proxy-auth");
    expect(init.method).toBe("POST");
    expect(init.headers).toEqual({ "Content-Type": "application/json" });
    expect(JSON.parse(init.body as string)).toEqual({
      code: "k",
      origin: "https://app.test",
      next: NEXT,
    });
  });

  it("drops its opener before loading the proxied app", async () => {
    const opener = app();
    const page = load(opener);
    page.replace.mockImplementation(() => expect(page.self.opener).toBeNull());
    await page.deliver({
      source: opener as never,
      origin: "https://app.test",
      data: code(),
    });
    expect(page.replace).toHaveBeenCalledWith(NEXT);
    expect(page.self.opener).toBeNull();
  });

  it("ignores a code from any window but its opener, and takes only one", async () => {
    const opener = app();
    const page = load(opener);
    await page.deliver({
      source: app() as never,
      origin: "https://evil.test",
      data: code("evil"),
    });
    expect(page.fetch).not.toHaveBeenCalled();
    await page.deliver({
      source: opener as never,
      origin: "https://app.test",
      data: code(),
    });
    await page.deliver({
      source: opener as never,
      origin: "https://app.test",
      data: code("again"),
    });
    expect(page.fetch).toHaveBeenCalledOnce();
  });

  it("stays put and says so when the code is refused", async () => {
    const opener = app();
    const page = load(opener, false);
    await page.deliver({
      source: opener as never,
      origin: "https://app.test",
      data: code(),
    });
    expect(page.replace).not.toHaveBeenCalled();
    expect(page.self.opener).toBe(opener);
    expect(page.note.textContent).toContain("opened again from ShellCN");
  });

  it("says so at once when nothing opened it", () => {
    const page = load(null);
    expect(page.note.textContent).toContain("opened again from ShellCN");
  });
});
