import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "@/stores/auth";
import { userStorageKey } from "@/composables/useUserStorage";
import { createRouter, createMemoryHistory } from "vue-router";
import { installFetch } from "../test/fetchMock";
import { useConnectionsStore } from "../stores/connections";
import { useAuthStore } from "../stores/auth";
import { Role } from "../constants/roles";
import ConnectionSidebar from "./ConnectionSidebar.vue";
import type { ConnectionSummary } from "../types/projection";

vi.mock("vue-draggable-plus", () => ({
  VueDraggable: {
    name: "VueDraggable",
    props: ["modelValue", "disabled"],
    emits: ["update:modelValue", "start", "end"],
    template: '<div data-draggable="true"><slot /></div>',
  },
}));

const routes = [
  { path: "/", name: "home", component: { template: "<div />" } },
  {
    path: "/connections/:id",
    name: "connection",
    component: { template: "<div />" },
  },
];

function router() {
  return createRouter({ history: createMemoryHistory(), routes });
}

const icon = { type: "lucide" as const, value: "server" };
const connections: ConnectionSummary[] = [
  {
    id: "c-root",
    name: "Bastion",
    protocol: "ssh",
    icon,
    transport: "direct",
    sortOrder: 1,
  },
  {
    id: "c-prod",
    name: "Prod DB",
    protocol: "postgres",
    icon,
    transport: "direct",
    folderId: "f2",
    sortOrder: 0,
  },
];

function many(n: number): ConnectionSummary[] {
  return Array.from({ length: n }, (_, i) => ({
    id: `c-${i}`,
    name: `conn-${String(i).padStart(4, "0")}`,
    protocol: "ssh",
    icon,
    transport: "direct" as const,
    sortOrder: i,
  }));
}

let scrollTops: number[] = [];
const scrollTopDescriptor = Object.getOwnPropertyDescriptor(
  Element.prototype,
  "scrollTop",
);

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
  useAuthStore().user = { id: "u1", username: "u1", roles: [] };
  scrollTops = [];
  Object.defineProperty(Element.prototype, "scrollTop", {
    configurable: true,
    get: () => 0,
    set: (v: number) => scrollTops.push(v),
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  if (scrollTopDescriptor) {
    Object.defineProperty(Element.prototype, "scrollTop", scrollTopDescriptor);
  }
});

function mountSidebar(props: { activeId: string | null; query: string }) {
  return mount(ConnectionSidebar, {
    props,
    global: { plugins: [router()] },
  });
}

describe("ConnectionSidebar", () => {
  it("scrolls the active connection into view after load", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = many(400);

    mountSidebar({ activeId: "c-300", query: "" });
    await flushPromises();

    expect(scrollTops.at(-1)).toBeGreaterThan(300 * 44 - 400);
  });

  it("does not auto-scroll when the active connection changes after mount", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    await wrapper.setProps({ activeId: "c-root" });
    await flushPromises();

    expect(scrollTops).toEqual([]);
  });

  it("renders folders and expands the active connection folder", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.folders = [
      { id: "f1", name: "Production", color: "blue", sortOrder: 0 },
      {
        id: "f2",
        parentId: "f1",
        name: "Databases",
        color: "teal",
        sortOrder: 0,
      },
    ];
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: "c-prod", query: "" });
    await flushPromises();

    expect(wrapper.text()).toContain("Production");
    expect(wrapper.text()).toContain("Databases");
    expect(wrapper.text()).toContain("Prod DB");

    const connectionButton = wrapper.get(
      '[data-connection-id="c-prod"] button',
    );
    expect(connectionButton.attributes("title")).toBe("Prod DB");
    // The accessible name is the visible text behind a screen-reader "Open".
    expect(connectionButton.attributes("aria-label")).toBeUndefined();
    expect(connectionButton.get(".sr-only").text()).toBe("Open");
    expect(connectionButton.text()).toContain("Prod DB");
    const statusId = connectionButton.attributes("aria-describedby")!;
    expect(wrapper.get(`[id="${statusId}"]`).classes()).toContain("sr-only");
    // The row is named by its content, so the name matches what is on screen.
    const row = wrapper.get('[data-row-key="c:c-prod"]');
    expect(row.attributes("aria-label")).toBeUndefined();
    expect(row.text()).toContain("postgres");

    const folderButton = wrapper.get('[data-folder-id="f2"] button');
    expect(folderButton.attributes("aria-label")).toBe("Collapse Databases");
    expect(folderButton.attributes("aria-expanded")).toBe("true");
    expect(wrapper.get('[data-row-key="c:c-prod"]').classes()).toContain(
      "pl-4",
    );
    expect(
      JSON.parse(
        localStorage.getItem(
          userStorageKey("u1", "connection-folders.expanded"),
        ) ?? "{}",
      ),
    ).toMatchObject({ f2: true });
  });

  it("shows the plugin title, environment and favourite on a row", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.plugins = [
      {
        name: "postgres",
        title: "PostgreSQL",
        icon,
        category: { key: "db", label: "DB" } as never,
      },
    ];
    conns.connections = [
      {
        ...connections[1]!,
        folderId: undefined,
        environment: "prod",
        favorite: true,
      },
    ];

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    const row = wrapper.get('[data-connection-id="c-prod"]');
    expect(row.text()).toContain("PostgreSQL");
    expect(row.text()).not.toContain("postgres ");
    expect(row.text()).toContain("PROD");
    expect(row.find('[title="Favourite"]').exists()).toBe(true);
  });

  it("locks drag-and-drop while searching", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.folders = [
      { id: "f2", name: "Databases", color: "teal", sortOrder: 0 },
    ];
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: null, query: "prod" });
    await flushPromises();
    const draggable = () => wrapper.findComponent({ name: "VueDraggable" });
    expect(draggable().props("disabled")).toBe(true);

    await wrapper.setProps({ query: "" });
    await flushPromises();
    expect(draggable().props("disabled")).toBe(false);
  });

  it("virtualises a thousand connections and still finds the last by name", async () => {
    vi.useFakeTimers();
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = many(1000);

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    const rendered = wrapper.findAll("[data-connection-id]").length;
    expect(rendered).toBeGreaterThan(0);
    expect(rendered).toBeLessThan(60);
    expect(wrapper.text()).not.toContain("more — search");
    expect(wrapper.get('[data-test="connection-count"]').text()).toBe("1000");
    expect((wrapper.vm as unknown as { rows: unknown[] }).rows).toHaveLength(
      1000,
    );

    await wrapper.setProps({ query: "conn-0999" });
    vi.advanceTimersByTime(200);
    await flushPromises();
    expect(wrapper.findAll("[data-connection-id]")).toHaveLength(1);
    expect(wrapper.text()).toContain("conn-0999");
  });

  it("reveals a top shadow after the connection list scrolls", async () => {
    installFetch(() => ({ body: { ok: true } }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();

    const shadow = wrapper.get("[data-sidebar-scroll-shadow]");
    const scroller = wrapper.get("[data-sidebar-scroll-region]");
    expect(shadow.classes()).toContain("opacity-0");

    Object.defineProperty(scroller.element, "scrollTop", {
      value: 24,
      configurable: true,
    });
    await scroller.trigger("scroll");

    expect(shadow.classes()).toContain("opacity-100");
  });

  it("suppresses row hover while dragging and highlights the dropped row", async () => {
    installFetch((url) => {
      if (url.endsWith("/api/connections")) return { body: connections };
      if (url.endsWith("/api/connection-folders")) return { body: [] };
      return { body: { ok: true } };
    });
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();

    const draggable = wrapper.findComponent({ name: "VueDraggable" });
    const item = () => wrapper.get('[data-connection-id="c-root"]');
    expect(item().classes()).toContain("hover:bg-surface-100");

    draggable.vm.$emit("start", { oldIndex: 1 });
    await flushPromises();
    expect(item().classes()).not.toContain("hover:bg-surface-100");

    // Rows: Prod DB (0), Bastion (1). Drag Bastion to the top.
    draggable.vm.$emit("end", { oldIndex: 1, newIndex: 0 });
    await flushPromises();
    expect(item().classes()).not.toContain("hover:bg-surface-100");
    expect(item().classes()).toContain("bg-surface-100");

    await wrapper.get("[data-sidebar-scroll-region]").trigger("pointermove");
    await flushPromises();
    expect(item().classes()).toContain("hover:bg-surface-100");
    expect(item().classes()).not.toContain("bg-surface-100");
  });

  it("persists a drag into an expanded folder", async () => {
    let saved: Record<string, unknown> | null = null;
    installFetch((url, init) => {
      if (url.endsWith("/api/connections/layout") && init?.method === "PUT") {
        saved = JSON.parse(String(init.body));
      }
      if (url.endsWith("/api/connections")) return { body: connections };
      if (url.endsWith("/api/connection-folders")) {
        return {
          body: [{ id: "f1", name: "Production", color: "blue", sortOrder: 0 }],
        };
      }
      return { body: { ok: true } };
    });
    localStorage.setItem(
      userStorageKey("u1", "connection-folders.expanded"),
      JSON.stringify({ f1: true }),
    );
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.folders = [
      { id: "f1", name: "Production", color: "blue", sortOrder: 0 },
    ];
    conns.connections = [
      { ...connections[0]! },
      { ...connections[1]!, folderId: undefined, sortOrder: 5 },
    ];

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    // Rows: Production (0), Bastion (1), Prod DB (2). Drop Prod DB right
    // under the expanded folder.
    const draggable = wrapper.findComponent({ name: "VueDraggable" });
    draggable.vm.$emit("start", { oldIndex: 2 });
    draggable.vm.$emit("end", { oldIndex: 2, newIndex: 1 });

    await vi.waitFor(() => expect(saved).not.toBeNull());
    expect(saved).toMatchObject({
      items: expect.arrayContaining([
        { connectionId: "c-prod", folderId: "f1", sortOrder: 0 },
        { connectionId: "c-root", sortOrder: 1 },
      ]),
      folders: [{ folderId: "f1", sortOrder: 0 }],
    });
  });

  it("moves the row picked up even when the list scrolls mid-drag", async () => {
    let saved: { items: { connectionId: string; sortOrder: number }[] } | null =
      null;
    installFetch((url, init) => {
      if (url.endsWith("/api/connections/layout") && init?.method === "PUT") {
        saved = JSON.parse(String(init.body));
      }
      return { body: { ok: true } };
    });
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = many(400);

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    const draggable = wrapper.findComponent({ name: "VueDraggable" });
    const scroller = wrapper.get("[data-sidebar-scroll-region]");

    expect(wrapper.find('[data-row-key="c:c-200"]').exists()).toBe(false);
    draggable.vm.$emit("start", { oldIndex: 2 });
    await flushPromises();
    Object.defineProperty(scroller.element, "scrollTop", {
      value: 6000,
      configurable: true,
    });
    await scroller.trigger("scroll");
    await flushPromises();
    // A bounded reach around the window is in the DOM while dragging, so
    // auto-scroll shows real rows without rendering the whole catalogue.
    const rendered = wrapper.findAll("[data-row-key]").length;
    expect(rendered).toBeGreaterThan(300);
    expect(rendered).toBeLessThan(400);
    expect(wrapper.find('[data-row-key="c:c-399"]').exists()).toBe(false);
    expect(
      wrapper.find('[data-row-key="c:c-200"] [data-drag-stand-in]').text(),
    ).toContain("conn-0200");
    expect(wrapper.find('[data-connection-id="c-2"]').exists()).toBe(true);

    wrapper
      .findComponent({ name: "VueDraggable" })
      .vm.$emit("end", { newIndex: 0 });
    await vi.waitFor(() => expect(saved).not.toBeNull());
    const order = [...saved!.items]
      .sort((a, b) => a.sortOrder - b.sortOrder)
      .map((i) => i.connectionId);
    expect(order.slice(0, 4)).toEqual(["c-2", "c-0", "c-1", "c-3"]);
  });

  it("exposes a tree with positions and roving arrow-key focus", async () => {
    installFetch(() => ({ body: { ok: true } }));
    localStorage.setItem(
      userStorageKey("u1", "connection-folders.expanded"),
      JSON.stringify({ f2: true }),
    );
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.folders = [
      { id: "f2", name: "Databases", color: "teal", sortOrder: 0 },
    ];
    conns.connections = connections;

    const wrapper = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    expect(wrapper.find('[role="tree"]').exists()).toBe(true);
    const items = wrapper.findAll('[role="treeitem"]');
    expect(
      items.map((i) => [
        i.attributes("aria-level"),
        i.attributes("aria-posinset"),
        i.attributes("aria-setsize"),
        i.attributes("tabindex"),
      ]),
    ).toEqual([
      ["1", "1", "2", "0"],
      ["2", "1", "1", "-1"],
      ["1", "2", "2", "-1"],
    ]);
    expect(items[0]!.attributes("aria-expanded")).toBe("true");

    await items[0]!.trigger("keydown", { key: "End" });
    await flushPromises();
    expect(
      wrapper.findAll('[role="treeitem"]')[2]!.attributes("tabindex"),
    ).toBe("0");

    await items[0]!.trigger("keydown", { key: "ArrowLeft" });
    await flushPromises();
    expect(wrapper.findAll('[role="treeitem"]')).toHaveLength(2);
  });

  it("words its empty state for the user's role", async () => {
    installFetch(() => ({ body: [] }));
    const conns = useConnectionsStore();
    conns.loaded = true;
    conns.connections = [];
    const auth = useAuthStore();
    auth.user = { id: "u", username: "v", roles: [Role.Viewer] } as never;
    const viewer = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    expect(viewer.text()).toContain("No connections shared with you yet");
    expect(viewer.text()).not.toContain("Use the + above");
    viewer.unmount();

    auth.user = { id: "u", username: "o", roles: [Role.Operator] } as never;
    const operator = mountSidebar({ activeId: null, query: "" });
    await flushPromises();
    expect(operator.text()).toContain("Use the + above to add your first one.");
    operator.unmount();
  });
});
