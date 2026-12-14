import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import PrimeVue from "primevue/config";
import DashboardGrid from "../DashboardGrid.vue";
import type { DashboardCell } from "@/types/projection";
import {
  deletePreference,
  getPreference,
  setPreference,
} from "@/api/preferences";

vi.mock("@/api/preferences", () => ({
  getPreference: vi.fn(),
  setPreference: vi.fn(async () => ({})),
  deletePreference: vi.fn(async () => undefined),
}));
vi.mock("@/composables/useNotify", () => ({
  useNotify: () => ({ error: vi.fn(), success: vi.fn() }),
}));

const cells: DashboardCell[] = [
  { key: "cpu", label: "CPU", panel: "metrics" },
  { key: "mem", label: "Memory", panel: "metrics" },
  { key: "logs", label: "Logs", panel: "log_stream", span: 2 },
];

function mountGrid() {
  return mount(DashboardGrid, {
    props: { connectionId: "c1", cells, layoutKey: "dashboard.connection" },
    global: {
      plugins: [PrimeVue],
      stubs: { AppIcon: true, PanelHost: true, MetricsRangePicker: true },
    },
    attachTo: document.body,
  });
}

function order(w: ReturnType<typeof mountGrid>): string[] {
  return w
    .findAll("[data-test=dashboard-cell]")
    .map((c) => c.attributes("data-cell-key") ?? "");
}

beforeEach(() => {
  vi.mocked(getPreference).mockResolvedValue(undefined);
  vi.mocked(setPreference).mockClear();
  vi.mocked(deletePreference).mockClear();
});
afterEach(() => {
  vi.useRealTimers();
  document.body.innerHTML = "";
});

describe("dashboard arrange mode", () => {
  it("shows the saved arrangement of this connection's dashboard", async () => {
    vi.mocked(getPreference).mockResolvedValue({
      key: "dashboard.connection",
      value: {
        v: 1,
        items: [
          { key: "logs", span: 1, rows: 5 },
          { key: "cpu", span: 2 },
        ],
      },
      updatedAt: "",
    });
    const w = mountGrid();
    await flushPromises();
    expect(getPreference).toHaveBeenCalledWith("dashboard.connection", {
      connectionId: "c1",
    });
    expect(order(w)).toEqual(["logs", "cpu", "mem"]);
    const logs = w.find("[data-cell-key=logs]");
    expect(logs.attributes("style")).toContain("height: 20rem");
    expect(logs.classes()).not.toContain("@3xl:col-span-2");
    expect(w.find("[data-cell-key=cpu]").classes()).toContain(
      "@3xl:col-span-2",
    );
    w.unmount();
  });

  it("shows arrange controls only in arrange mode", async () => {
    const w = mountGrid();
    await flushPromises();
    expect(w.findAll("[data-test=dashboard-cell-arrange]")).toHaveLength(0);
    const toggle = w.find("[data-test=dashboard-arrange]");
    expect(toggle.attributes("aria-pressed")).toBe("false");
    await toggle.trigger("click");
    expect(toggle.attributes("aria-pressed")).toBe("true");
    expect(w.findAll("[data-test=dashboard-cell-arrange]")).toHaveLength(3);
    expect(w.findAll("[data-test=dashboard-cell-resize]")).toHaveLength(3);
    w.unmount();
  });

  it("moves a panel by keyboard, announces it, keeps focus and saves once on Done", async () => {
    vi.useFakeTimers();
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");

    const handle = () =>
      w.find("[data-test=dashboard-cell-arrange][data-cell-key=cpu]");
    await handle().trigger("keydown", { key: "ArrowDown" });
    await flushPromises();
    expect(order(w)).toEqual(["mem", "cpu", "logs"]);
    expect(w.find("[data-test=dashboard-announcer]").text()).toBe(
      "CPU moved to position 2 of 3.",
    );
    expect(document.activeElement).toBe(handle().element);

    await handle().trigger("keydown", { key: "End" });
    await flushPromises();
    expect(order(w)).toEqual(["mem", "logs", "cpu"]);

    for (const key of ["ArrowDown", "End"]) {
      await handle().trigger("keydown", { key });
      await flushPromises();
      expect(w.find("[data-test=dashboard-announcer]").text()).toBe(
        "CPU is already last.",
      );
    }
    await handle().trigger("keydown", { key: "Home" });
    await handle().trigger("keydown", { key: "Home" });
    await flushPromises();
    expect(w.find("[data-test=dashboard-announcer]").text()).toBe(
      "CPU is already first.",
    );
    await handle().trigger("keydown", { key: "End" });
    await flushPromises();

    vi.advanceTimersByTime(60_000);
    await flushPromises();
    expect(setPreference).not.toHaveBeenCalled();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    await flushPromises();
    expect(setPreference).toHaveBeenCalledTimes(1);
    expect(setPreference).toHaveBeenCalledWith(
      "dashboard.connection",
      {
        v: 1,
        items: [
          { key: "mem", span: 1 },
          { key: "logs", span: 2 },
          { key: "cpu", span: 1 },
        ],
      },
      { connectionId: "c1" },
      {},
    );
    w.unmount();
    expect(setPreference).toHaveBeenCalledTimes(1);
  });

  it("saves unsaved edits when the page is left or the panel unmounts", async () => {
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    const mem = w.find("[data-test=dashboard-cell-arrange][data-cell-key=mem]");
    await mem.trigger("keydown", { key: "Home" });
    window.dispatchEvent(new Event("pagehide"));
    await flushPromises();
    expect(setPreference).toHaveBeenCalledTimes(1);
    expect(vi.mocked(setPreference).mock.calls[0][3]).toEqual({
      keepalive: true,
    });

    await mem.trigger("keydown", { key: "End" });
    w.unmount();
    await flushPromises();
    expect(setPreference).toHaveBeenCalledTimes(2);
  });

  it("starts a keyboard-opened menu on its first enabled item", async () => {
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    await w
      .find("[data-test=dashboard-cell-arrange][data-cell-key=mem]")
      .trigger("click", { detail: 0 });
    await flushPromises();
    const list = document.querySelector<HTMLElement>("[role=menu]")!;
    const active = list.getAttribute("aria-activedescendant");
    expect(active).toBeTruthy();
    expect(document.getElementById(active!)?.textContent).toContain(
      "Move first",
    );
    w.unmount();
  });

  it("returns focus to the handle when its menu closes without focusing it", async () => {
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    const handle = w.find(
      "[data-test=dashboard-cell-arrange][data-cell-key=mem]",
    );
    await handle.trigger("click");
    await flushPromises();
    expect(document.querySelector("[role=menu]")).not.toBeNull();
    // Closed by a click on nothing focusable, which leaves focus on <body>.
    (document.activeElement as HTMLElement | null)?.blur();
    document.body.click();
    await flushPromises();
    expect(document.activeElement).toBe(handle.element);
    w.unmount();
  });

  it("resizes by keyboard and resets to the manifest layout", async () => {
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    expect(w.find("[data-test=dashboard-reset]").exists()).toBe(false);

    const mem = w.find("[data-test=dashboard-cell-arrange][data-cell-key=mem]");
    await mem.trigger("keydown", { key: "ArrowRight", shiftKey: true });
    await flushPromises();
    expect(w.find("[data-cell-key=mem]").classes()).toContain(
      "@3xl:col-span-2",
    );
    expect(w.find("[data-test=dashboard-announcer]").text()).toBe(
      "Memory is full width.",
    );

    await w.find("[data-test=dashboard-reset]").trigger("click");
    await flushPromises();
    expect(deletePreference).toHaveBeenCalledWith("dashboard.connection", {
      connectionId: "c1",
    });
    expect(w.find("[data-cell-key=mem]").classes()).not.toContain(
      "@3xl:col-span-2",
    );
    w.unmount();
  });

  it("leaves modified arrow keys to the browser", async () => {
    const w = mountGrid();
    await flushPromises();
    await w.find("[data-test=dashboard-arrange]").trigger("click");
    await w
      .find("[data-test=dashboard-cell-arrange][data-cell-key=cpu]")
      .trigger("keydown", { key: "ArrowDown", altKey: true });
    await flushPromises();
    expect(order(w)).toEqual(["cpu", "mem", "logs"]);
    w.unmount();
  });
});

describe("dashboard with one card", () => {
  it("offers nothing to arrange", async () => {
    const w = mount(DashboardGrid, {
      props: {
        connectionId: "c1",
        cells: [cells[2]],
        layoutKey: "dashboard.connection",
      },
      global: {
        plugins: [PrimeVue],
        stubs: { AppIcon: true, PanelHost: true },
      },
    });
    await flushPromises();
    expect(w.find("[data-test=dashboard-arrange]").exists()).toBe(false);
    w.unmount();
  });
});
