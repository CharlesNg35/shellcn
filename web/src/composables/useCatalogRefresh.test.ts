import { defineComponent } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useConnectionsStore } from "../stores/connections";
import { useAuthStore } from "../stores/auth";
import {
  AGENT_PRESENCE_MS,
  CATALOG_REVALIDATE_MS,
  useCatalogRefresh,
} from "./useCatalogRefresh";

let visibility: DocumentVisibilityState = "visible";
let catalog: { id: string; name: string; transport: string }[] = [];
let version = 1;
let reads: { path: string; conditional: boolean; status: number }[] = [];

function setVisibility(state: DocumentVisibilityState): void {
  visibility = state;
  document.dispatchEvent(new Event("visibilitychange"));
}

function respond(path: string, init?: RequestInit): Response {
  const etag = `"v${version}"`;
  const asked = new Headers(init?.headers).get("If-None-Match");
  const body =
    path === "/api/connections"
      ? catalog
      : path === "/api/connection-folders"
        ? []
        : null;
  if (body === null) return new Response("[]", { status: 200 });
  const status = asked === etag ? 304 : 200;
  reads.push({ path, conditional: Boolean(asked), status });
  if (status === 304)
    return new Response(null, { status, headers: { ETag: etag } });
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ETag: etag },
  });
}

async function mountWithCatalog(transports: string[]) {
  catalog = transports.map((transport, i) => ({
    id: `c${i}`,
    name: `n${i}`,
    transport,
  }));
  signIn("u1");
  await useConnectionsStore().load();
  reads = [];
  return mount(
    defineComponent({ setup: () => useCatalogRefresh(), template: "<div />" }),
  );
}

async function advance(ms: number): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  await flushPromises();
}

function signIn(id: string): void {
  useAuthStore().user = { id, username: id, roles: ["admin"] } as never;
}

function connectionReads() {
  return reads.filter((r) => r.path === "/api/connections");
}

beforeEach(() => {
  vi.useFakeTimers();
  setActivePinia(createPinia());
  visibility = "visible";
  version = 1;
  reads = [];
  vi.spyOn(document, "visibilityState", "get").mockImplementation(
    () => visibility,
  );
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) =>
      respond(new URL(String(input), "http://x").pathname, init),
    ),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("useCatalogRefresh", () => {
  it("revalidates an unchanged catalog as a 304 and keeps the list it holds", async () => {
    const wrapper = await mountWithCatalog(["direct", "direct"]);
    const conns = useConnectionsStore();
    const held = conns.connections;
    await advance(CATALOG_REVALIDATE_MS);
    expect(connectionReads()).toEqual([
      { path: "/api/connections", conditional: true, status: 304 },
    ]);
    expect(conns.connections).toBe(held);
    wrapper.unmount();
  });

  it("picks up a change made elsewhere within one revalidation", async () => {
    const wrapper = await mountWithCatalog(["direct"]);
    catalog = [{ id: "c0", name: "renamed", transport: "direct" }];
    version += 1;
    await advance(CATALOG_REVALIDATE_MS);
    expect(useConnectionsStore().connections[0].name).toBe("renamed");
    wrapper.unmount();
  });

  it("re-reads in full for agent presence while an agent connection is listed", async () => {
    const wrapper = await mountWithCatalog(["direct", "agent"]);
    await advance(AGENT_PRESENCE_MS);
    expect(connectionReads()).toEqual([
      { path: "/api/connections", conditional: false, status: 200 },
    ]);
    wrapper.unmount();
  });

  it("takes a sibling tab's read instead of making its own", async () => {
    const wrapper = await mountWithCatalog(["direct"]);
    const tab = useConnectionsStore();
    await advance(CATALOG_REVALIDATE_MS / 2);

    catalog = [{ id: "c0", name: "renamed", transport: "direct" }];
    version += 1;
    setActivePinia(createPinia());
    signIn("u1");
    await useConnectionsStore().revalidate();
    await vi.waitFor(() => expect(tab.connections[0].name).toBe("renamed"));

    await advance(CATALOG_REVALIDATE_MS / 2);
    expect(connectionReads()).toEqual([
      { path: "/api/connections", conditional: false, status: 200 },
    ]);
    wrapper.unmount();
  });

  it("ignores a sibling tab signed in as someone else", async () => {
    const wrapper = await mountWithCatalog(["direct"]);
    const tab = useConnectionsStore();

    catalog = [{ id: "theirs", name: "operator-only", transport: "direct" }];
    version += 1;
    setActivePinia(createPinia());
    signIn("u2");
    const other = useConnectionsStore();
    await other.revalidate();
    await vi.waitFor(() =>
      expect(other.connections[0].name).toBe("operator-only"),
    );
    await flushPromises();
    expect(tab.connections.map((c) => c.id)).toEqual(["c0"]);
    wrapper.unmount();
  });

  it("stays quiet while hidden and revalidates once when shown", async () => {
    const wrapper = await mountWithCatalog(["agent"]);
    setVisibility("hidden");
    await advance(CATALOG_REVALIDATE_MS * 3);
    expect(connectionReads()).toEqual([]);
    setVisibility("visible");
    await flushPromises();
    expect(connectionReads()).toEqual([
      { path: "/api/connections", conditional: true, status: 304 },
    ]);
    wrapper.unmount();
  });
});
