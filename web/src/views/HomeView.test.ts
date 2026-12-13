import { describe, expect, it, beforeEach } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { installFetch } from "@/test/fetchMock";
import { useConnectionsStore } from "@/stores/connections";
import {
  ConnLiveState,
  useConnectionStatusStore,
} from "@/stores/connectionStatus";
import type { ConnectionSummary } from "@/types/projection";
import HomeView from "./HomeView.vue";

const summary = (patch: Partial<ConnectionSummary>): ConnectionSummary =>
  ({
    id: "c1",
    name: "db",
    protocol: "demo",
    transport: "direct",
    online: true,
    ...patch,
  }) as ConnectionSummary;

let served: ConnectionSummary[] = [];

beforeEach(() => {
  setActivePinia(createPinia());
  served = [];
  installFetch((url) => {
    if (url.includes("/connection-folders")) return { body: [] };
    if (url.includes("/connections")) return { body: served };
    return { body: [] };
  });
});

async function mountHome() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "home", component: HomeView },
      { path: "/c/:id", name: "connection", component: HomeView },
    ],
  });
  const wrapper = mount(HomeView, { global: { plugins: [router] } });
  await flushPromises();
  return wrapper;
}

function attention(wrapper: Awaited<ReturnType<typeof mountHome>>): string {
  const stat = wrapper
    .findAll("dl > div")
    .find((d) => d.find("dt").text() === "Need attention");
  return stat!.find("dd").text();
}

describe("HomeView", () => {
  it("counts connections whose last session failed, as recorded by the server", async () => {
    const conns = useConnectionsStore();
    conns.connections = [summary({})];
    conns.loaded = true;
    served = [
      summary({ health: "error", healthCause: "refused" }),
      summary({ id: "c2", name: "ok", health: "ok" }),
    ];
    const wrapper = await mountHome();
    expect(attention(wrapper)).toBe("1");
    expect(wrapper.find('[data-test="home-health"]').text()).toContain("db");
  });

  it("lets this tab's live state override the recorded health", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    served = [summary({ health: "error" })];
    useConnectionStatusStore().applySession("c1", {
      state: ConnLiveState.Connected,
    } as never);
    const wrapper = await mountHome();
    expect(attention(wrapper)).toBe("0");
  });

  it("lists the most recent failures first", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    served = [
      summary({
        id: "old",
        name: "old-db",
        health: "error",
        healthAt: "2026-01-01T00:00:00Z",
      }),
      summary({
        id: "new",
        name: "new-db",
        health: "error",
        healthAt: "2026-06-01T00:00:00Z",
      }),
    ];
    const wrapper = await mountHome();
    const text = wrapper.find('[data-test="home-health"]').text();
    expect(text.indexOf("new-db")).toBeLessThan(text.indexOf("old-db"));
  });
});
