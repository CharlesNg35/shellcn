import { describe, expect, it, beforeEach, afterEach, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { createMemoryHistory, createRouter } from "vue-router";
import { installFetch } from "@/test/fetchMock";
import { useConnectionsStore } from "@/stores/connections";
import { useAuthStore } from "@/stores/auth";
import { useConnectionDialogsStore } from "@/stores/connectionDialogs";
import { Role } from "@/constants/roles";
import { pluginSummary as plugin } from "@/test/plugins";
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

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function mountHome() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "home", component: HomeView },
      { path: "/c/:id", name: "connection", component: HomeView },
      { path: "/settings/protocols", name: "protocols", component: HomeView },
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

  it("says why each connection needs attention, most severe first", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    served = [
      summary({
        id: "a",
        name: "slow-db",
        health: "error",
        healthCause: "timeout",
      }),
      summary({
        id: "b",
        name: "bad-login",
        health: "error",
        healthCause: "auth",
      }),
      summary({
        id: "c",
        name: "swapped",
        health: "error",
        healthCause: "identity_changed",
      }),
      summary({ id: "d", name: "odd", health: "error", healthCause: "weird" }),
    ];
    const wrapper = await mountHome();
    const cards = wrapper
      .find('[data-test="home-health"]')
      .findAll("[data-home-connection]")
      .map((c) => c.text());
    expect(cards).toHaveLength(4);
    expect(cards[0]).toContain("swapped");
    expect(cards[0]).toContain("Server identity changed");
    expect(cards[1]).toContain("Authentication failed");
    expect(cards[2]).toContain("Timed out");
    expect(cards[3]).toContain("Last connection failed");
    expect(cards.join(" ")).not.toContain("Idle");
  });

  it("shows the first cards and lets the user show them all", async () => {
    const conns = useConnectionsStore();
    conns.loaded = true;
    served = Array.from({ length: 12 }, (_, i) =>
      summary({
        id: `e${i}`,
        name: `e${i}`,
        health: "error",
        healthCause: "refused",
      }),
    );
    const wrapper = await mountHome();
    const section = () => wrapper.find('[data-test="home-health"]');
    expect(section().findAll("[data-home-connection]")).toHaveLength(8);
    const toggle = section().find('[data-test="home-health-toggle"]');
    expect(toggle.text()).toBe("Show all 12");
    await toggle.trigger("click");
    expect(section().findAll("[data-home-connection]")).toHaveLength(12);
    expect(section().find('[data-test="home-health-toggle"]').text()).toBe(
      "Show fewer",
    );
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

  describe("with no connections", () => {
    function seed(roles: Role[]) {
      useAuthStore().user = { id: "u", username: "ada", roles } as never;
      const conns = useConnectionsStore();
      conns.loaded = true;
      conns.plugins = [
        plugin("ssh", "shell", 1),
        plugin("postgresql", "sql", 2),
      ];
    }

    it("offers the create dialog, preset per protocol", async () => {
      seed([Role.Operator]);
      const wrapper = await mountHome();
      const empty = wrapper.find('[data-test="home-empty"]');
      expect(empty.text()).toContain("Create your first connection");
      const dialogs = useConnectionDialogsStore();
      const tile = empty
        .findAll("li button")
        .find((b) => b.text().includes("POSTGRESQL"))!;
      // Named by its content, so the name holds all the visible text.
      expect(tile.attributes("aria-label")).toBeUndefined();
      await tile.trigger("click");
      expect(dialogs.visible).toBe(true);
      expect(dialogs.protocol).toBe("postgresql");
      await empty.find('[data-test="home-empty-create"]').trigger("click");
      expect(dialogs.protocol).toBeNull();
      expect(empty.text()).not.toContain("Manage protocols");
      // One primary action: the header's button gives way to the empty state's.
      expect(
        wrapper.findAll("button").filter((b) => b.text() === "New connection"),
      ).toHaveLength(1);
    });

    it("shows whole rows of tiles for the grid's column count", async () => {
      seed([Role.Admin]);
      useConnectionsStore().plugins = Array.from({ length: 20 }, (_, i) =>
        plugin(`p${String(i).padStart(2, "0")}`, `cat${i % 5}`, i % 5),
      );
      let notify: (() => void) | undefined;
      vi.stubGlobal(
        "ResizeObserver",
        class {
          constructor(cb: () => void) {
            notify = cb;
          }
          observe() {}
          unobserve() {}
          disconnect() {}
        },
      );
      const realStyle = window.getComputedStyle;
      vi.spyOn(window, "getComputedStyle").mockImplementation((el) => {
        const style = realStyle(el);
        if (el instanceof HTMLUListElement)
          return { ...style, gridTemplateColumns: "208px 208px 208px" };
        return style;
      });
      const wrapper = await mountHome();
      const tiles = () =>
        wrapper.findAll('[data-test="home-empty"] ul > li').length;
      expect(tiles()).toBe(8);
      notify?.();
      await flushPromises();
      expect(tiles()).toBe(9);
      expect(wrapper.find('[data-test="home-empty"]').text()).toContain(
        "Browse all 20 protocols",
      );
    });

    it("tells a viewer to ask for access instead", async () => {
      seed([Role.Viewer]);
      const wrapper = await mountHome();
      const empty = wrapper.find('[data-test="home-empty"]');
      expect(empty.text()).toContain("No connections shared with you yet");
      expect(empty.find("button").exists()).toBe(false);
    });
  });
});
