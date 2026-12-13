import { defineComponent } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createMemoryHistory, createRouter } from "vue-router";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api/client";
import { useConnectionsStore } from "../stores/connections";
import { useWorkspaceStore } from "../stores/workspace";
import {
  CONNECTION_GONE_DETAIL,
  CONNECTION_GONE_SUMMARY,
  useConnectionGone,
} from "./useConnectionGone";

const warn = vi.fn();
vi.mock("./useNotify", () => ({
  useNotify: () => ({ warn, success: vi.fn(), error: vi.fn(), info: vi.fn() }),
}));

let catalog: { id: string; name: string; transport: string }[] = [];
let gone = new Set<string>();

function respond(path: string): Response {
  const json = (status: number, body: unknown, headers = {}) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json", ...headers },
    });
  if (path === "/api/connections") return json(200, catalog);
  if (path === "/api/connection-folders" || path === "/api/plugins")
    return json(200, []);
  const id = /^\/api\/connections\/([^/]+)/.exec(path)?.[1];
  if (id && gone.has(id))
    return json(
      404,
      { error: "record not found" },
      {
        "X-ShellCN-Connection": "gone",
      },
    );
  return json(404, { error: "no such pod" });
}

async function setup(openId?: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "home", component: { template: "<div />" } },
      {
        path: "/c/:id",
        name: "connection",
        component: { template: "<div />" },
      },
    ],
  });
  await router.push(openId ? `/c/${openId}` : "/");
  await router.isReady();
  await useConnectionsStore().load();
  const wrapper = mount(
    defineComponent({ setup: () => useConnectionGone(), template: "<div />" }),
    { global: { plugins: [router] } },
  );
  return { router, wrapper };
}

beforeEach(() => {
  setActivePinia(createPinia());
  warn.mockReset();
  gone = new Set();
  catalog = [
    { id: "c1", name: "one", transport: "direct" },
    { id: "c2", name: "two", transport: "direct" },
  ];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) =>
      respond(new URL(String(input), "http://x").pathname),
    ),
  );
});

afterEach(() => vi.unstubAllGlobals());

describe("useConnectionGone", () => {
  it("drops a connection the server calls gone, once, and leaves its workspace", async () => {
    const { router, wrapper } = await setup("c1");
    const ws = useWorkspaceStore();
    ws.setConnected("c1", true);
    gone.add("c1");
    catalog = catalog.filter((c) => c.id !== "c1");

    await Promise.allSettled([
      api.get("/connections/c1/x/pods.list"),
      api.post("/connections/c1/session"),
    ]);
    await flushPromises();

    expect(ws.isConnected("c1")).toBe(false);
    expect(useConnectionsStore().byId("c1")).toBeUndefined();
    expect(router.currentRoute.value.name).toBe("home");
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn).toHaveBeenCalledWith(
      CONNECTION_GONE_SUMMARY,
      CONNECTION_GONE_DETAIL,
    );
    wrapper.unmount();
  });

  it("ignores a 404 for something inside a connection that still exists", async () => {
    const { router, wrapper } = await setup("c1");
    await api.get("/connections/c1/x/pods.get").catch(() => undefined);
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/c/c1");
    expect(warn).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("leaves an open connection the catalog stops listing", async () => {
    const { router, wrapper } = await setup("c2");
    catalog = catalog.filter((c) => c.id !== "c2" && c.id !== "c1");
    await useConnectionsStore().refresh();
    await flushPromises();
    expect(router.currentRoute.value.name).toBe("home");
    expect(warn).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });

  it("stays quiet when signing out empties the catalog", async () => {
    const { router, wrapper } = await setup("c1");
    useWorkspaceStore().setConnected("c1", true);
    useConnectionsStore().reset();
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/c/c1");
    expect(warn).not.toHaveBeenCalled();
    wrapper.unmount();
  });
});
