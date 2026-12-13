import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, inject } from "vue";
import { STREAM_RELOAD } from "@/composables/useStream";
import { flushPromises, mount } from "@vue/test-utils";
import DashboardGrid from "./DashboardGrid.vue";
import type { DashboardCell } from "@/types/projection";

vi.mock("@/api/preferences", () => ({
  getPreference: vi.fn(async () => undefined),
  setPreference: vi.fn(async () => ({})),
  deletePreference: vi.fn(async () => undefined),
}));

const observers: FakeObserver[] = [];
class FakeObserver {
  targets: Element[] = [];
  readonly callback: IntersectionObserverCallback;
  constructor(callback: IntersectionObserverCallback) {
    this.callback = callback;
    observers.push(this);
  }
  observe(el: Element) {
    this.targets.push(el);
  }
  unobserve() {}
  disconnect() {
    this.targets = [];
  }
  takeRecords() {
    return [];
  }
}

function reveal(index: number): void {
  for (const observer of observers) {
    const target = observer.targets[0];
    if (!target) continue;
    const cells = document.querySelectorAll('[data-test="dashboard-cell"]');
    if (cells[index] !== target) continue;
    observer.callback(
      [
        {
          isIntersecting: true,
          target,
        } as unknown as IntersectionObserverEntry,
      ],
      observer as unknown as IntersectionObserver,
    );
  }
}

let mounts = 0;
let reloadsSeen: number[] = [];
const PanelHostStub = defineComponent({
  props: { panel: { type: String, default: "" } },
  setup(props) {
    mounts += 1;
    reloadsSeen.push(inject(STREAM_RELOAD, null)?.value ?? -1);
    return () => h("div", { class: "panel-host" }, props.panel);
  },
});

const cells: DashboardCell[] = [
  { key: "a", label: "Alpha", panel: "metrics" },
  { key: "b", label: "Beta", panel: "table" },
  { key: "c", label: "Gamma", panel: "timeline" },
];

beforeEach(() => {
  observers.length = 0;
  mounts = 0;
  reloadsSeen = [];
  vi.stubGlobal("IntersectionObserver", FakeObserver);
});
afterEach(() => vi.unstubAllGlobals());

function mountGrid(list: DashboardCell[] = cells) {
  return mount(DashboardGrid, {
    props: { connectionId: "c1", cells: list, layoutKey: "dashboard.test" },
    global: { stubs: { AppIcon: true, PanelHost: PanelHostStub } },
    attachTo: document.body,
  });
}

describe("DashboardGrid lazy cells", () => {
  it("mounts a cell only once it nears the viewport", async () => {
    const w = mountGrid();
    await flushPromises();
    expect(w.findAll(".panel-host")).toHaveLength(0);
    expect(w.findAll('[aria-busy="true"]')).toHaveLength(3);

    reveal(1);
    await flushPromises();
    expect(w.findAll(".panel-host").map((n) => n.text())).toEqual(["table"]);
    expect(mounts).toBe(1);
    w.unmount();
  });

  it("reloads a single cell without touching the others and skips panels with their own refresh", async () => {
    const w = mountGrid();
    await flushPromises();
    reveal(0);
    reveal(2);
    await flushPromises();
    expect(mounts).toBe(2);
    const reloads = w.findAll('[data-test="dashboard-cell-reload"]');
    expect(reloads).toHaveLength(1);
    expect(
      w
        .findAll('[data-test="dashboard-cell"]')[2]
        .find('[data-test="dashboard-cell-reload"]')
        .exists(),
    ).toBe(false);
    await reloads[0].trigger("click");
    await flushPromises();
    expect(mounts).toBe(3);
    expect(w.findAll(".panel-host")).toHaveLength(2);
    // The remounted panel is told to open a fresh stream, not reattach.
    expect(reloadsSeen).toEqual([0, 0, 1]);
    w.unmount();
  });

  it("sizes content-height cards to their content and gives the card the only reload", async () => {
    const w = mountGrid([
      { key: "env", label: "Environment", panel: "metrics" },
      { key: "engine", label: "Engine", panel: "object_detail" },
      { key: "disk", label: "Disk", panel: "table" },
    ]);
    await flushPromises();
    reveal(0);
    reveal(1);
    reveal(2);
    await flushPromises();
    const bodies = w.findAll('[data-test="dashboard-cell-body"]');
    expect(bodies.map((b) => b.classes().includes("min-h-80"))).toEqual([
      false,
      false,
      true,
    ]);
    const reloads = w
      .findAll('[data-test="dashboard-cell"]')
      .map((c) => c.find('[data-test="dashboard-cell-reload"]').exists());
    expect(reloads).toEqual([true, true, false]);
    w.unmount();
  });
});
