import { afterEach, describe, expect, it, vi } from "vitest";
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import HTTPClientPanel from "./HTTPClientPanel.vue";

vi.mock("../../codemirror", () => ({
  createCodeMirrorEditor: () => ({ view: { destroy() {} } }),
  editorValue: () => "",
  setEditorValue: () => {},
  setEditorLanguage: () => {},
  setEditorReadOnly: () => {},
  syncCodeMirrorTheme: () => {},
}));

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "Content-Type": "application/json" },
  });
}

const mounted: { unmount(): void }[] = [];

function mountPanel(config: Record<string, unknown> = {}) {
  const w = mount(HTTPClientPanel, {
    props: {
      connectionId: "c1",
      source: { routeId: "http.exec" },
      config,
    },
    attachTo: document.body,
  });
  mounted.push(w);
  return w;
}

function button(w: ReturnType<typeof mountPanel>, text: string) {
  return w.findAll("button").find((b) => b.text() === text)!;
}

afterEach(() => {
  mounted.splice(0).forEach((w) => w.unmount());
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});
// Registered last so it runs first: a mounted TabList keeps a timer that
// would otherwise fire after the environment is torn down.
enableAutoUnmount(afterEach);

describe("HTTPClientPanel", () => {
  it("sends the composed request with params and enabled headers", async () => {
    const fetchMock = vi.fn<
      (url: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(async () =>
      jsonResponse({
        status: 200,
        statusText: "OK",
        headers: { "content-type": "application/json" },
        body: '{"ok":true}',
      }),
    );
    vi.stubGlobal("fetch", fetchMock);
    const w = mountPanel({ defaultUrl: "/health", defaultMethod: "GET" });

    await w.get('input[aria-label="Request URL"]').setValue("/health?a=1");
    expect(w.findAll('[data-test="param-row"]')).toHaveLength(1);
    await button(w, "Send").trigger("click");
    await flushPromises();

    const init = fetchMock.mock.calls[0][1]!;
    expect(JSON.parse(String(init.body))).toEqual({
      method: "GET",
      url: "/health?a=1",
      headers: [{ key: "Content-Type", value: "application/json" }],
      body: "",
    });
    const meta = w.get('[data-test="http-response-meta"]').text();
    expect(meta).toContain("200 OK");
    expect(meta).toMatch(/\d+ B/);
  });

  it("updates the URL when a param is edited", async () => {
    vi.stubGlobal("fetch", vi.fn());
    const w = mountPanel({ defaultUrl: "/s?q=one" });
    await w.get('input[aria-label="param 1 value"]').setValue("two words");
    expect(
      (w.get('input[aria-label="Request URL"]').element as HTMLInputElement)
        .value,
    ).toBe("/s?q=two%20words");
  });

  it("cancels an in-flight request and keeps the stale response out", async () => {
    let release: ((r: Response) => void) | undefined;
    let signal: AbortSignal | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: RequestInfo | URL, init?: RequestInit) => {
        signal = init?.signal ?? undefined;
        return new Promise<Response>((resolve) => {
          release = resolve;
        });
      }),
    );
    const w = mountPanel({ defaultUrl: "/slow" });
    await button(w, "Send").trigger("click");
    await flushPromises();
    await button(w, "Cancel").trigger("click");
    await flushPromises();

    expect(signal?.aborted).toBe(true);
    expect(w.text()).toContain("Request cancelled.");
    release?.(jsonResponse({ status: 200, body: "late" }));
    await flushPromises();
    expect(w.text()).not.toContain("200");
    expect(button(w, "Send").exists()).toBe(true);
  });

  it("sends with Ctrl+Enter", async () => {
    const fetchMock = vi.fn(async () => jsonResponse({ status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const w = mountPanel({ defaultUrl: "/k" });
    await w
      .get('input[aria-label="Request URL"]')
      .trigger("keydown", { key: "Enter", ctrlKey: true });
    await flushPromises();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("flags a body too large to display", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({ status: 200, body: "x".repeat(2 * 1024 * 1024 + 10) }),
      ),
    );
    const w = mountPanel({ defaultUrl: "/big" });
    await button(w, "Send").trigger("click");
    await flushPromises();
    expect(w.find('[data-test="http-body-truncated"]').exists()).toBe(true);
  });

  it("explains a missing URL instead of sending", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const w = mountPanel();
    await button(w, "Send").trigger("click");
    await flushPromises();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(w.text()).toContain("Enter a request URL.");
  });

  it("reacts to config default changes", async () => {
    vi.stubGlobal("fetch", vi.fn());
    const w = mountPanel({ defaultUrl: "/a" });
    await w.setProps({ config: { defaultUrl: "/b" } });
    expect(
      (w.get('input[aria-label="Request URL"]').element as HTMLInputElement)
        .value,
    ).toBe("/b");
  });
});
