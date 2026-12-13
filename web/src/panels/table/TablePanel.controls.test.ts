import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import TablePanel from "./TablePanel.vue";
import { ROW_REF, type Column, type TableControl } from "@/types/projection";

const columns: Column[] = [
  { key: "name", label: "Name" },
  { key: "state", label: "State" },
];
const activeOnly: TableControl = {
  param: "state",
  label: "Active only",
  on: "active",
  default: "active",
};

let urls: URL[] = [];

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  seedConnection();
  urls = [];
  installFetch((url) => {
    const u = new URL(url, "http://h");
    urls.push(u);
    const state = u.searchParams.get("p.state");
    const items = [
      {
        [ROW_REF]: { kind: "s", name: "a", uid: "a" },
        name: "a",
        state: "active",
      },
      ...(state
        ? []
        : [
            {
              [ROW_REF]: { kind: "s", name: "b", uid: "b" },
              name: "b",
              state: "idle",
            },
          ]),
    ];
    return { body: { items, nextCursor: "", total: items.length } };
  });
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function mountTable(config: Record<string, unknown>) {
  return mount(TablePanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      source: { routeId: "pg.sessions", params: { db: "shop" } },
      config: { columns, ...config },
    },
  });
}

describe("TablePanel controls", () => {
  it("watches with the same control params it lists with, and rewatches when they change", async () => {
    const tickets: Record<string, string>[] = [];
    const sockets: { closed: boolean }[] = [];
    vi.stubGlobal(
      "WebSocket",
      class {
        closed = false;
        constructor() {
          sockets.push(this);
        }
        addEventListener(): void {}
        send(): void {}
        close(): void {
          this.closed = true;
        }
      },
    );
    installFetch((url, init) => {
      if (url.endsWith("/tickets")) {
        tickets.push(JSON.parse(String(init?.body)).params);
        return { body: { ticket: "t" } };
      }
      return { body: { items: [], nextCursor: "", total: 0 } };
    });
    const w = mountTable({
      controls: [activeOnly],
      watch: { routeId: "pg.sessions.watch", params: { db: "shop" } },
    });
    await flushPromises();
    expect(tickets.at(-1)).toEqual({ db: "shop", state: "active" });

    await w.get('[data-test="table-control-state"] input').setValue(false);
    await flushPromises();
    expect(sockets[0].closed).toBe(true);
    expect(tickets.at(-1)).toEqual({ db: "shop" });
    w.unmount();
  });

  it("sends a toggle's value with the source params and reloads when it flips", async () => {
    const w = mountTable({ controls: [activeOnly] });
    await flushPromises();
    expect(urls.at(-1)!.searchParams.get("p.state")).toBe("active");
    expect(urls.at(-1)!.searchParams.get("p.db")).toBe("shop");
    expect(w.findAll("tbody tr")).toHaveLength(1);

    await w.get('[data-test="table-control-state"] input').setValue(false);
    await flushPromises();
    expect(urls.at(-1)!.searchParams.has("p.state")).toBe(false);
    expect(w.findAll("tbody tr")).toHaveLength(2);
    w.unmount();

    // The choice is remembered for the next time this table opens.
    const again = mountTable({ controls: [activeOnly] });
    await flushPromises();
    expect(urls.at(-1)!.searchParams.has("p.state")).toBe(false);
    again.unmount();
  });

  it("sends a select's chosen option and omits an empty one", async () => {
    const kind: TableControl = {
      param: "kind",
      label: "Kind",
      type: "select",
      default: "user",
      options: [
        { value: "", label: "All" },
        { value: "user", label: "User" },
      ],
    };
    const w = mountTable({ controls: [kind] });
    await flushPromises();
    expect(urls.at(-1)!.searchParams.get("p.kind")).toBe("user");
    w.unmount();
  });
});

describe("TablePanel auto-refresh", () => {
  it("pauses and resumes polling, and polls at a chosen interval", async () => {
    vi.useFakeTimers();
    const w = mountTable({ refreshIntervalMs: 1000 });
    await flushPromises();
    const reads = () => urls.length;
    const start = reads();
    await vi.advanceTimersByTimeAsync(1000);
    expect(reads()).toBe(start + 1);

    const pause = w.get('[data-test="table-auto-refresh-pause"]');
    expect(pause.attributes("aria-pressed")).toBe("false");
    expect(pause.attributes("aria-label")).toBe("Pause auto-refresh, 1 s");
    expect(pause.text()).toBe("1 s");
    await pause.trigger("click");
    expect(pause.attributes("aria-pressed")).toBe("true");
    expect(pause.attributes("aria-label")).toBe("Pause auto-refresh, Paused");
    expect(pause.text()).toBe("Paused");
    await vi.advanceTimersByTimeAsync(5000);
    expect(reads()).toBe(start + 1);

    // Resuming catches up at once, then keeps the cadence.
    await pause.trigger("click");
    await flushPromises();
    expect(reads()).toBe(start + 2);
    await vi.advanceTimersByTimeAsync(1000);
    expect(reads()).toBe(start + 3);
    w.unmount();
  });

  it("offers no auto-refresh control on a table that does not refresh", async () => {
    const w = mountTable({});
    await flushPromises();
    expect(w.find('[data-test="table-auto-refresh"]').exists()).toBe(false);
    w.unmount();
  });
});
