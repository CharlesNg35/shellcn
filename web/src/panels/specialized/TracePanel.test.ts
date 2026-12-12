import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
import TracePanel from "./TracePanel.vue";
import type { TraceSpan } from "./trace/traceTree";

function mountTrace(spans: TraceSpan[]) {
  installFetch(() => ({ body: { traceId: "t1", spans } }));
  return mount(TracePanel, {
    props: { connectionId: "c1", source: { routeId: "trace" } },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("TracePanel", () => {
  it("collapses and expands a subtree", async () => {
    const w = mountTrace([
      { id: "root", name: "GET /users", durationMs: 50, startMs: 0 },
      { id: "db", parentId: "root", name: "select", durationMs: 5, startMs: 1 },
    ]);
    await flushPromises();
    expect(w.text()).toContain("select");

    await w.get('button[aria-label="Collapse GET /users"]').trigger("click");
    expect(w.text()).not.toContain("select");
    expect(w.text()).toContain("1 hidden");

    await w.get('button[aria-label="Expand GET /users"]').trigger("click");
    expect(w.text()).toContain("select");
  });

  it("caps rendered spans with a visible notice", async () => {
    const spans: TraceSpan[] = [{ id: "r", name: "root", durationMs: 1 }];
    for (let i = 0; i < 2500; i++) {
      spans.push({ id: `s${i}`, parentId: "r", name: `s${i}`, durationMs: 1 });
    }
    const w = mountTrace(spans);
    await flushPromises();
    expect(w.get('[data-test="trace-truncated"]').text()).toContain(
      "Showing 2000 of 2501",
    );
  });

  it("renders cyclic and orphan spans instead of dropping them", async () => {
    const w = mountTrace([
      { id: "a", parentId: "b", name: "alpha", durationMs: 1 },
      { id: "b", parentId: "a", name: "beta", durationMs: 1 },
      { id: "c", parentId: "c", name: "gamma", durationMs: 1 },
      { id: "d", parentId: "missing", name: "delta", durationMs: 1 },
    ]);
    await flushPromises();
    for (const name of ["alpha", "beta", "gamma", "delta"]) {
      expect(w.text()).toContain(name);
    }
    expect(w.get('[data-test="trace-count"]').text()).toContain("4 spans");
  });

  it("shows a service legend for multi-service traces", async () => {
    const w = mountTrace([
      { id: "a", name: "a", service: "api", durationMs: 1 },
      { id: "b", parentId: "a", name: "b", service: "db", durationMs: 1 },
    ]);
    await flushPromises();
    const legend = w.get('[data-test="trace-legend"]').text();
    expect(legend).toContain("api");
    expect(legend).toContain("db");
  });

  it("drops a stale load after the source changes", async () => {
    let release: ((value: Response) => void) | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = String(input);
        if (url.includes("old")) {
          return new Promise<Response>((resolve) => {
            release = resolve;
          });
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              spans: [{ id: "n", name: "new trace", durationMs: 1 }],
            }),
            { headers: { "Content-Type": "application/json" } },
          ),
        );
      }),
    );
    const w = mount(TracePanel, {
      props: { connectionId: "c1", source: { routeId: "old" } },
    });
    await flushPromises();
    await w.setProps({ source: { routeId: "new" } });
    await flushPromises();
    release?.(
      new Response(
        JSON.stringify({
          spans: [{ id: "o", name: "old trace", durationMs: 1 }],
        }),
        { headers: { "Content-Type": "application/json" } },
      ),
    );
    await flushPromises();
    expect(w.text()).toContain("new trace");
    expect(w.text()).not.toContain("old trace");
  });
});
