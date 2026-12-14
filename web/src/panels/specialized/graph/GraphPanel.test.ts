import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ToastService from "primevue/toastservice";
import { installFetch } from "@/test/fetchMock";
import GraphPanel from "./GraphPanel.vue";

const notify = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
}));
const flow = vi.hoisted(() => ({
  lastNodes: null as unknown,
  nodeProps: [] as unknown[],
  setViewport: null as unknown as ReturnType<typeof vi.fn>,
}));
// Every measured element reports this size, so a test can resize the panel.
const size = vi.hoisted(() => ({ width: 800, height: 600 }));

vi.mock("@vueuse/core", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@vueuse/core")>();
  const { ref: vueRef } = await import("vue");
  const width = vueRef(size.width);
  const height = vueRef(size.height);
  Object.defineProperties(size, {
    width: { get: () => width.value, set: (v: number) => (width.value = v) },
    height: { get: () => height.value, set: (v: number) => (height.value = v) },
  });
  return { ...actual, useElementSize: () => ({ width, height }) };
});

vi.mock("@/composables/useNotify", () => ({ useNotify: () => notify }));
vi.mock("@xyflow/vue", async () => {
  const {
    computed,
    defineComponent: define,
    ref: vueRef,
    watch,
  } = await import("vue");
  const stub = define({ template: "<div />" });
  return {
    VueFlow: define({
      props: ["nodes", "edges", "onlyRenderVisibleElements"],
      emits: ["node-click", "node-double-click", "move-start"],
      setup(props) {
        watch(
          () => props.nodes,
          (nodes) => flow.nodeProps.push(nodes),
          { immediate: true },
        );
      },
      template:
        '<div data-test="graph" class="vue-flow" @pointerdown="$emit(\'move-start\', { event: $event })"><button v-for="n in nodes" :key="n.id" type="button" :data-node="n.id" @click="$emit(\'node-click\', { node: n })" @dblclick="$emit(\'node-double-click\', { node: n })">{{ n.data.label }}</button><slot /></div>',
    }),
    Background: stub,
    Controls: stub,
    MiniMap: stub,
    Handle: define({ props: ["type", "position", "id"], template: "<div />" }),
    Position: { Left: "left", Right: "right", Top: "top", Bottom: "bottom" },
    MarkerType: { ArrowClosed: "arrowclosed" },
    setupVueFlow: () => ({
      getNode: vi.fn(() => undefined),
      getEdges: vueRef([]),
      addSelectedNodes: vi.fn(),
      updateEdge: vi.fn(),
      setViewport: (flow.setViewport = vi.fn(() => Promise.resolve(true))),
      viewport: vueRef({ x: 0, y: 0, zoom: 1 }),
      viewportInitialized: computed(() => true),
    }),
    getSmoothStepPath: () => ["M0 0 L10 10", 5, 5, 0, 0],
    getViewportForBounds: () => ({ x: 0, y: 0, zoom: 1 }),
  };
});

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "Content-Type": "application/json" },
  });
}

const twoNodes = {
  nodes: [
    {
      id: "api",
      label: "API",
      group: "service",
      properties: { runtime: "go" },
    },
    { id: "db", label: "Database", group: "database" },
  ],
  edges: [
    { source: "api", target: "db", label: "queries" },
    { source: "db", target: "api", label: "notifies" },
  ],
};

function mountPanel(props: Record<string, unknown> = {}) {
  return mount(GraphPanel, {
    props: { connectionId: "c1", source: { routeId: "graph" }, ...props },
    global: { plugins: [ToastService] },
    attachTo: document.body,
  });
}

beforeEach(() => {
  flow.nodeProps = [];
  vi.clearAllMocks();
  installFetch(() => ({ body: twoNodes }));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("GraphPanel", () => {
  it("renders nodes and shows details with relations on select", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(w.text()).toContain("API");
    expect(w.get('[data-test="graph-counts"]').text()).toContain("2 nodes");
    await w.get('[data-node="api"]').trigger("click");
    expect(w.text()).toContain("runtime");
    expect(w.text()).toContain("2 relations");
    w.unmount();
  });

  it("keeps graph content visible during refresh", async () => {
    let calls = 0;
    let resolveRefresh: ((value: Response) => void) | undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn(() => {
        calls += 1;
        if (calls === 1) {
          return Promise.resolve(
            json({ nodes: [{ id: "api", label: "API" }], edges: [] }),
          );
        }
        return new Promise((resolve) => {
          resolveRefresh = resolve;
        });
      }),
    );
    const w = mountPanel();
    await flushPromises();
    await w.get('button[aria-label="Refresh graph"]').trigger("click");
    await flushPromises();
    expect(w.find('[data-test="panel-loader"]').exists()).toBe(false);
    expect(w.text()).toContain("API");
    resolveRefresh?.(json({ nodes: [{ id: "worker", label: "Worker" }] }));
    await flushPromises();
    expect(w.text()).toContain("Worker");
    w.unmount();
  });

  it("shows the new resource's graph when switching during a load", async () => {
    const pending: Array<(r: Response) => void> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Promise<Response>((resolve) => {
            pending.push(resolve);
          }),
      ),
    );
    const w = mountPanel({
      resource: { kind: "database", uid: "a", name: "a" },
    });
    await flushPromises();
    await w.setProps({ resource: { kind: "database", uid: "b", name: "b" } });
    await flushPromises();
    expect(pending).toHaveLength(2);
    pending[1](json({ nodes: [{ id: "b1", label: "From B" }] }));
    await flushPromises();
    pending[0](json({ nodes: [{ id: "a1", label: "From A" }] }));
    await flushPromises();
    expect(w.text()).toContain("From B");
    expect(w.text()).not.toContain("From A");
    w.unmount();
  });

  it("caps the first render and expands on request", async () => {
    const nodes = Array.from({ length: 180 }, (_, i) => ({ id: `n${i}` }));
    installFetch(() => ({ body: { nodes, edges: [] } }));
    const w = mountPanel();
    await flushPromises();
    const cap = w.get('[data-test="graph-cap"]');
    expect(cap.text()).toContain("Showing 150 of 180 nodes");
    expect(w.findAll("[data-node]")).toHaveLength(150);
    await cap
      .findAll("button")
      .find((b) => b.text().includes("Show all"))!
      .trigger("click");
    expect(w.findAll("[data-node]")).toHaveLength(180);
    expect(w.find('[data-test="graph-cap"]').exists()).toBe(false);
    w.unmount();
  });

  it("replaces Show more with a limit notice at the display ceiling", async () => {
    const nodes = Array.from({ length: 1700 }, (_, i) => ({ id: `n${i}` }));
    installFetch(() => ({ body: { nodes, edges: [] } }));
    const w = mountPanel();
    await flushPromises();
    const cap = () => w.get('[data-test="graph-cap"]');
    expect(cap().text()).not.toContain("Show all");
    for (let i = 0; i < 9; i++) {
      await cap()
        .findAll("button")
        .find((b) => b.text().startsWith("Show"))!
        .trigger("click");
      await flushPromises();
    }
    expect(w.findAll("[data-node]")).toHaveLength(1500);
    expect(cap().text()).toContain("Showing 1500 of 1700 nodes");
    expect(cap().find('[data-test="graph-ceiling"]').text()).toContain(
      "Display limit of 1500 nodes reached",
    );
    expect(cap().findAll("button")).toHaveLength(0);
    w.unmount();
  }, 30_000);

  it("filters edges without re-laying out nodes", async () => {
    const w = mountPanel();
    await flushPromises();
    const before = flow.nodeProps.length;
    const counts = () => w.get('[data-test="graph-counts"]').text();
    expect(counts()).toContain("2 edges");
    await w
      .findAll("button")
      .find((b) => b.text().includes("queries"))!
      .trigger("click");
    expect(counts()).toContain("1 edge");
    expect(flow.nodeProps.length).toBe(before);
    w.unmount();
  });

  it("surfaces expand failures", async () => {
    installFetch((url) =>
      url.includes("expand")
        ? { status: 500, body: { error: "boom" } }
        : { body: twoNodes },
    );
    const w = mountPanel({ config: { expandRouteId: "expand" } });
    await flushPromises();
    await w.get('[data-node="api"]').trigger("dblclick");
    await flushPromises();
    expect(notify.error).toHaveBeenCalledWith(
      "Couldn't expand node",
      expect.any(String),
    );
    w.unmount();
  });

  it("adds expanded neighbours next to the node", async () => {
    installFetch((url) =>
      url.includes("expand")
        ? {
            body: {
              nodes: [{ id: "cache", label: "Cache" }],
              edges: [{ source: "api", target: "cache" }],
            },
          }
        : { body: twoNodes },
    );
    const w = mountPanel({ config: { expandRouteId: "expand" } });
    await flushPromises();
    await w.get('[data-node="api"]').trigger("dblclick");
    await flushPromises();
    expect(w.text()).toContain("Cache");
    expect(w.get('[data-test="graph-counts"]').text()).toContain("3 nodes");
    w.unmount();
  });

  it("refits a resized panel until the user moves the view", async () => {
    vi.useFakeTimers();
    try {
      size.width = 800;
      const wrapper = mountPanel();
      await vi.runAllTimersAsync();
      await flushPromises();
      flow.setViewport.mockClear();

      size.width = 500;
      await vi.advanceTimersByTimeAsync(200);
      await flushPromises();
      expect(flow.setViewport).toHaveBeenCalledTimes(1);

      await wrapper.get("[data-test=graph]").trigger("pointerdown");
      flow.setViewport.mockClear();
      size.width = 900;
      await vi.advanceTimersByTimeAsync(200);
      await flushPromises();
      expect(flow.setViewport).not.toHaveBeenCalled();
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
      size.width = 800;
    }
  });

  it("offers a list view of the nodes", async () => {
    const w = mountPanel();
    await flushPromises();
    await w
      .findAll("button")
      .find((b) => b.text().includes("List"))!
      .trigger("click");
    await flushPromises();
    expect(w.find('[data-test="graph"]').exists()).toBe(false);
    expect(w.find("table").text()).toContain("Database");
    w.unmount();
  });

  it("exports the whole graph as SVG built from the model", async () => {
    const w = mountPanel();
    await flushPromises();
    await w.get('button[aria-label="Export graph"]').trigger("click");
    await flushPromises();
    const svgItem = [...document.body.querySelectorAll("span")].find(
      (el) => el.textContent === "SVG",
    );
    let saved: Blob | undefined;
    const createObjectURL = vi.fn((blob: Blob) => {
      saved = blob;
      return "blob:graph";
    });
    vi.stubGlobal("URL", { createObjectURL, revokeObjectURL: vi.fn() });
    const click = vi.fn();
    const createElement = vi
      .spyOn(document, "createElement")
      .mockReturnValue({ click } as unknown as HTMLAnchorElement);
    svgItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await vi.waitFor(() => expect(click).toHaveBeenCalled());
    createElement.mockRestore();
    vi.unstubAllGlobals();
    expect(saved?.type).toBe("image/svg+xml");
    const svg = await saved!.text();
    expect(svg).toContain(">API<");
    expect(svg).toContain(">Database<");
    expect(notify.success).toHaveBeenCalledWith("Graph exported", "graph.svg");
    w.unmount();
  });

  it("shows a retryable error when the first load fails", async () => {
    installFetch(() => ({ status: 500, body: { error: "nope" } }));
    const w = mountPanel();
    await flushPromises();
    expect(w.find('[role="alert"]').exists()).toBe(true);
    w.unmount();
  });
});
