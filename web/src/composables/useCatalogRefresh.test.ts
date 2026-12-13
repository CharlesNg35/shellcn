import { defineComponent } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installFetch } from "../test/fetchMock";
import { useConnectionsStore } from "../stores/connections";
import { CATALOG_REFRESH_MS, useCatalogRefresh } from "./useCatalogRefresh";

let visibility: DocumentVisibilityState = "visible";
let catalog: { id: string; transport: string }[] = [];
let listCalls = 0;

function setVisibility(state: DocumentVisibilityState): void {
  visibility = state;
  document.dispatchEvent(new Event("visibilitychange"));
}

async function mountWithCatalog(transports: string[]) {
  catalog = transports.map((transport, i) => ({ id: `c${i}`, transport }));
  const conns = useConnectionsStore();
  await conns.load();
  listCalls = 0;
  return mount(
    defineComponent({
      setup: () => useCatalogRefresh(),
      template: "<div />",
    }),
  );
}

beforeEach(() => {
  vi.useFakeTimers();
  setActivePinia(createPinia());
  visibility = "visible";
  vi.spyOn(document, "visibilityState", "get").mockImplementation(
    () => visibility,
  );
  installFetch((url) => {
    if (url.endsWith("/api/connections")) {
      listCalls += 1;
      return { body: catalog };
    }
    if (url.endsWith("/api/connection-folders")) return { body: [] };
    if (url.endsWith("/api/plugins")) return { body: [] };
    return { status: 404, body: { error: "not found" } };
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("useCatalogRefresh", () => {
  it("leaves an idle workspace of direct connections alone", async () => {
    const wrapper = await mountWithCatalog(["direct", "direct"]);
    await vi.advanceTimersByTimeAsync(CATALOG_REFRESH_MS * 4);
    await flushPromises();
    expect(listCalls).toBe(0);
    wrapper.unmount();
  });

  it("polls while an agent connection is listed and the tab is visible", async () => {
    const wrapper = await mountWithCatalog(["direct", "agent"]);
    await vi.advanceTimersByTimeAsync(CATALOG_REFRESH_MS * 2);
    await flushPromises();
    expect(listCalls).toBe(2);

    setVisibility("hidden");
    await vi.advanceTimersByTimeAsync(CATALOG_REFRESH_MS * 3);
    await flushPromises();
    expect(listCalls).toBe(2);
    wrapper.unmount();
  });

  it("refreshes once when the tab is shown again", async () => {
    const wrapper = await mountWithCatalog(["direct"]);
    setVisibility("hidden");
    await flushPromises();
    setVisibility("visible");
    await flushPromises();
    expect(listCalls).toBe(1);
    await vi.advanceTimersByTimeAsync(CATALOG_REFRESH_MS * 2);
    await flushPromises();
    expect(listCalls).toBe(1);
    wrapper.unmount();
  });
});
